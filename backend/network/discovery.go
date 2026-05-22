package network

import (
	"encoding/json"
	"log"
	"net"
	"sync"
	"time"
)

type PeerInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IP        string `json:"ip"`
	Port      int    `json:"port"`
	Timestamp int64  `json:"timestamp"`
}

type Discovery struct {
	mu            sync.RWMutex
	peers         map[string]*PeerInfo
	localID       string
	localName     string
	localPort     int
	broadcastPort int
	stop          chan struct{}
	udpConn       *net.UDPConn
	onPeerJoin    func(PeerInfo)
	running       bool
	once          sync.Once
}

type BroadcastMsg struct {
	Type string   `json:"type"`
	Peer PeerInfo `json:"peer"`
}

func NewDiscovery(localID, localName string, localPort, broadcastPort int) *Discovery {
	return &Discovery{
		peers:         make(map[string]*PeerInfo),
		localID:       localID,
		localName:     localName,
		localPort:     localPort,
		broadcastPort: broadcastPort,
		stop:          make(chan struct{}),
	}
}

func (d *Discovery) OnPeerJoin(fn func(PeerInfo)) {
	d.onPeerJoin = fn
}

func (d *Discovery) Start() {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		return
	}
	d.running = true
	d.stop = make(chan struct{})
	d.mu.Unlock()

	go d.listenBroadcast()
	go d.periodicBroadcast()
	go d.peerCleanup()
}

func (d *Discovery) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.running {
		return
	}
	d.running = false

	close(d.stop)

	if d.udpConn != nil {
		d.udpConn.Close()
		d.udpConn = nil
	}
}

func (d *Discovery) Restart(newLocalPort, newBroadcastPort int) error {
	d.Stop()

	time.Sleep(100 * time.Millisecond)

	d.mu.Lock()
	d.localPort = newLocalPort
	d.broadcastPort = newBroadcastPort
	d.peers = make(map[string]*PeerInfo)
	d.mu.Unlock()

	d.Start()
	log.Printf("Discovery restarted with localPort=%d, broadcastPort=%d", newLocalPort, newBroadcastPort)
	return nil
}

func (d *Discovery) listenBroadcast() {
	addr, err := net.ResolveUDPAddr("udp", ":0")
	if err != nil {
		log.Printf("Failed to resolve UDP addr: %v", err)
		return
	}

	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Printf("Failed to listen UDP: %v", err)
		return
	}

	d.mu.Lock()
	d.udpConn = conn
	d.mu.Unlock()

	defer func() {
		conn.Close()
		d.mu.Lock()
		if d.udpConn == conn {
			d.udpConn = nil
		}
		d.mu.Unlock()
	}()

	interfaces, err := net.Interfaces()
	if err != nil {
		log.Printf("Failed to get interfaces: %v", err)
		return
	}

	for _, iface := range interfaces {
		if iface.Flags&net.FlagMulticast == 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		group := net.IPv4(239, 255, 0, 1)
		d.mu.RLock()
		multicastAddr := &net.UDPAddr{IP: group, Port: d.broadcastPort}
		d.mu.RUnlock()
		if err := conn.JoinGroup(&iface, multicastAddr); err != nil {
			continue
		}
	}

	buf := make([]byte, 4096)
	for {
		select {
		case <-d.stop:
			return
		default:
		}

		conn.SetReadDeadline(time.Now().Add(1 * time.Second))
		n, remoteAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				continue
			}
			select {
			case <-d.stop:
				return
			default:
			}
			continue
		}

		var msg BroadcastMsg
		if err := json.Unmarshal(buf[:n], &msg); err != nil {
			continue
		}

		if msg.Peer.ID == d.localID {
			continue
		}

		d.mu.Lock()
		if existing, ok := d.peers[msg.Peer.ID]; ok {
			existing.Timestamp = time.Now().Unix()
			existing.IP = msg.Peer.IP
			existing.Port = msg.Peer.Port
			existing.Name = msg.Peer.Name
		} else {
			msg.Peer.Timestamp = time.Now().Unix()
			d.peers[msg.Peer.ID] = &msg.Peer
			if d.onPeerJoin != nil {
				d.onPeerJoin(msg.Peer)
			}
		}
		d.mu.Unlock()

		if msg.Type == "discover" {
			d.sendResponse(remoteAddr)
		}
	}
}

func (d *Discovery) periodicBroadcast() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	d.broadcast("discover")

	for {
		select {
		case <-ticker.C:
			d.broadcast("discover")
		case <-d.stop:
			return
		}
	}
}

func (d *Discovery) broadcast(msgType string) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return
	}

	d.mu.RLock()
	localPort := d.localPort
	broadcastPort := d.broadcastPort
	d.mu.RUnlock()

	localIP := d.getLocalIP()
	peer := PeerInfo{
		ID:        d.localID,
		Name:      d.localName,
		IP:        localIP,
		Port:      localPort,
		Timestamp: time.Now().Unix(),
	}

	msg := BroadcastMsg{
		Type: msgType,
		Peer: peer,
	}

	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	for _, iface := range interfaces {
		if iface.Flags&net.FlagBroadcast == 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP.To4() == nil {
				continue
			}

			broadcastAddr := &net.UDPAddr{
				IP:   getBroadcastIP(ipNet),
				Port: broadcastPort,
			}

			conn, err := net.DialUDP("udp", nil, broadcastAddr)
			if err != nil {
				continue
			}
			conn.Write(data)
			conn.Close()
		}
	}
}

func (d *Discovery) sendResponse(addr *net.UDPAddr) {
	d.mu.RLock()
	localPort := d.localPort
	d.mu.RUnlock()

	localIP := d.getLocalIP()
	peer := PeerInfo{
		ID:        d.localID,
		Name:      d.localName,
		IP:        localIP,
		Port:      localPort,
		Timestamp: time.Now().Unix(),
	}

	msg := BroadcastMsg{
		Type: "response",
		Peer: peer,
	}

	data, _ := json.Marshal(msg)

	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return
	}
	conn.Write(data)
	conn.Close()
}

func (d *Discovery) peerCleanup() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			d.mu.Lock()
			now := time.Now().Unix()
			for id, peer := range d.peers {
				if now-peer.Timestamp > 60 {
					delete(d.peers, id)
				}
			}
			d.mu.Unlock()
		case <-d.stop:
			return
		}
	}
}

func (d *Discovery) GetPeers() []PeerInfo {
	d.mu.RLock()
	defer d.mu.RUnlock()

	result := make([]PeerInfo, 0, len(d.peers))
	for _, peer := range d.peers {
		result = append(result, *peer)
	}
	return result
}

func (d *Discovery) GetPorts() (localPort, broadcastPort int) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.localPort, d.broadcastPort
}

func (d *Discovery) getLocalIP() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}

	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP.To4() != nil {
				return ipNet.IP.String()
			}
		}
	}
	return "127.0.0.1"
}

func getBroadcastIP(ipNet *net.IPNet) net.IP {
	ip := ipNet.IP.To4()
	mask := ipNet.Mask
	broadcast := make(net.IP, len(ip))
	for i := range ip {
		broadcast[i] = ip[i] | ^mask[i]
	}
	return broadcast
}
