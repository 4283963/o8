package network

import (
	"clip-sync/clipboard"
	"clip-sync/crypto"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"sync"
	"time"
)

type SyncMessage struct {
	Type    string                  `json:"type"`
	Content clipboard.ClipboardContent `json:"content"`
}

type SyncServer struct {
	mu        sync.RWMutex
	listener  net.Listener
	port      int
	password  string
	clipboard *clipboard.Listener
	discovery *Discovery
	stop      chan struct{}
	running   bool
}

func NewSyncServer(port int, password string, cb *clipboard.Listener, disc *Discovery) *SyncServer {
	return &SyncServer{
		port:      port,
		password:  password,
		clipboard: cb,
		discovery: disc,
		stop:      make(chan struct{}),
	}
}

func (s *SyncServer) Start() error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	s.running = true
	s.stop = make(chan struct{})
	s.mu.Unlock()

	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", s.port))
	if err != nil {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
		return fmt.Errorf("failed to start TCP server on port %d: %w", s.port, err)
	}

	s.mu.Lock()
	s.listener = listener
	s.mu.Unlock()

	log.Printf("Sync server listening on port %d", s.port)

	go s.acceptConnections()
	return nil
}

func (s *SyncServer) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running {
		return
	}
	s.running = false

	close(s.stop)

	if s.listener != nil {
		s.listener.Close()
		s.listener = nil
	}
}

func (s *SyncServer) Restart(newPort int) error {
	s.Stop()

	time.Sleep(100 * time.Millisecond)

	s.mu.Lock()
	s.port = newPort
	s.mu.Unlock()

	if err := s.Start(); err != nil {
		log.Printf("Failed to restart sync server on port %d: %v", newPort, err)
		return err
	}

	log.Printf("Sync server restarted on port %d", newPort)
	return nil
}

func (s *SyncServer) acceptConnections() {
	for {
		select {
		case <-s.stop:
			return
		default:
		}

		s.mu.RLock()
		listener := s.listener
		s.mu.RUnlock()

		if listener == nil {
			return
		}

		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-s.stop:
				return
			default:
			}
			log.Printf("Accept error: %v", err)
			continue
		}

		go s.handleConnection(conn)
	}
}

func (s *SyncServer) handleConnection(conn net.Conn) {
	defer conn.Close()

	conn.SetReadDeadline(time.Now().Add(30 * time.Second))

	buf := make([]byte, 65536)
	n, err := conn.Read(buf)
	if err != nil {
		log.Printf("Read error: %v", err)
		return
	}

	var msg SyncMessage
	if err := json.Unmarshal(buf[:n], &msg); err != nil {
		log.Printf("Unmarshal error: %v", err)
		return
	}

	if msg.Type == "clipboard_update" {
		if msg.Content.Text != "" {
			decrypted, err := crypto.Decrypt(msg.Content.Text, s.password)
			if err != nil {
				log.Printf("Decrypt error: %v", err)
				return
			}
			msg.Content.Text = string(decrypted)
		}
		msg.Content.Source = "remote"
		s.clipboard.AddRemote(msg.Content)
		log.Printf("Received clipboard update from remote")
	}
}

func (s *SyncServer) Broadcast(content clipboard.ClipboardContent) {
	if content.IsPrivate {
		log.Printf("Private content detected, skipping network broadcast")
		return
	}

	peers := s.discovery.GetPeers()
	if len(peers) == 0 {
		return
	}

	msg := SyncMessage{
		Type:    "clipboard_update",
		Content: content,
	}

	if msg.Content.Text != "" {
		encrypted, err := crypto.Encrypt([]byte(msg.Content.Text), s.password)
		if err != nil {
			log.Printf("Encrypt error: %v", err)
			return
		}
		msg.Content.Text = encrypted
	}

	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("Marshal error: %v", err)
		return
	}

	for _, peer := range peers {
		go s.sendToPeer(peer, data)
	}
}

func (s *SyncServer) sendToPeer(peer PeerInfo, data []byte) {
	addr := fmt.Sprintf("%s:%d", peer.IP, peer.Port)
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		log.Printf("Failed to connect to peer %s: %v", peer.Name, err)
		return
	}
	defer conn.Close()

	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err = conn.Write(data)
	if err != nil {
		log.Printf("Failed to send to peer %s: %v", peer.Name, err)
	}
}

func (s *SyncServer) GetPort() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.port
}
