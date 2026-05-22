package api

import (
	"clip-sync/clipboard"
	"clip-sync/network"
	"clip-sync/privacy"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

type API struct {
	mu            sync.RWMutex
	clipboard     *clipboard.Listener
	discovery     *network.Discovery
	privacyMgr    *privacy.PrivacyManager
	port          int
	mux           *http.ServeMux
	clients       map[*websocket.Conn]bool
	hub           chan []byte
	server        *http.Server
	running       bool
	onUpdatePorts func(syncPort, apiPort, broadcastPort *int) error
}

func NewAPI(port int, cb *clipboard.Listener, disc *network.Discovery, pm *privacy.PrivacyManager) *API {
	api := &API{
		clipboard:  cb,
		discovery:  disc,
		privacyMgr: pm,
		port:       port,
		mux:        http.NewServeMux(),
		clients:    make(map[*websocket.Conn]bool),
		hub:        make(chan []byte, 256),
	}

	api.setupRoutes()
	return api
}

func (a *API) setupRoutes() {
	a.mux.HandleFunc("/api/history", a.handleHistory)
	a.mux.HandleFunc("/api/peers", a.handlePeers)
	a.mux.HandleFunc("/api/category", a.handleCategory)
	a.mux.HandleFunc("/api/delete", a.handleDelete)
	a.mux.HandleFunc("/api/clear", a.handleClear)
	a.mux.HandleFunc("/api/config", a.handleConfig)
	a.mux.HandleFunc("/api/config/ports", a.handleUpdatePorts)
	a.mux.HandleFunc("/api/privacy/rules", a.handlePrivacyRules)
	a.mux.HandleFunc("/api/privacy/rules/", a.handlePrivacyRuleByID)
	a.mux.HandleFunc("/api/privacy/clear", a.handleClearPrivate)
	a.mux.HandleFunc("/api/privacy/stats", a.handlePrivacyStats)
	a.mux.HandleFunc("/ws", a.handleWebSocket)
}

func (a *API) OnUpdatePorts(fn func(syncPort, apiPort, broadcastPort *int) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.onUpdatePorts = fn
}

func (a *API) Start() error {
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return nil
	}
	a.running = true
	a.mu.Unlock()

	addr := ":" + strconv.Itoa(a.port)
	a.server = &http.Server{
		Addr:    addr,
		Handler: a.mux,
	}

	go a.broadcastToClients()

	go func() {
		log.Printf("API server listening on port %d", a.port)
		if err := a.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("API server error: %v", err)
			a.mu.Lock()
			a.running = false
			a.mu.Unlock()
		}
	}()

	return nil
}

func (a *API) Stop() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.running {
		return nil
	}
	a.running = false

	for client := range a.clients {
		client.Close()
		delete(a.clients, client)
	}

	if a.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.server.Shutdown(ctx); err != nil {
			log.Printf("API server shutdown error: %v", err)
			return err
		}
		a.server = nil
	}

	return nil
}

func (a *API) Restart(newPort int) error {
	if err := a.Stop(); err != nil {
		log.Printf("Failed to stop API server: %v", err)
		return err
	}

	time.Sleep(100 * time.Millisecond)

	a.mu.Lock()
	a.port = newPort
	a.hub = make(chan []byte, 256)
	a.clients = make(map[*websocket.Conn]bool)
	a.mu.Unlock()

	if err := a.Start(); err != nil {
		log.Printf("Failed to restart API server on port %d: %v", newPort, err)
		return err
	}

	log.Printf("API server restarted on port %d", newPort)
	return nil
}

func (a *API) BroadcastUpdate(content clipboard.ClipboardContent) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if !a.running {
		return
	}

	data, _ := json.Marshal(map[string]interface{}{
		"type":    "new_clipboard",
		"content": content,
	})

	select {
	case a.hub <- data:
	default:
		log.Printf("Hub channel full, dropping broadcast")
	}
}

func (a *API) broadcastToClients() {
	for {
		a.mu.RLock()
		hub := a.hub
		a.mu.RUnlock()

		if hub == nil {
			return
		}

		msg, ok := <-hub
		if !ok {
			return
		}

		a.mu.RLock()
		clients := make([]*websocket.Conn, 0, len(a.clients))
		for client := range a.clients {
			clients = append(clients, client)
		}
		a.mu.RUnlock()

		for _, client := range clients {
			err := client.WriteMessage(websocket.TextMessage, msg)
			if err != nil {
				a.mu.Lock()
				client.Close()
				delete(a.clients, client)
				a.mu.Unlock()
			}
		}
	}
}

func (a *API) handleHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	history := a.clipboard.GetHistory()
	json.NewEncoder(w).Encode(history)
}

func (a *API) handlePeers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	peers := a.discovery.GetPeers()
	json.NewEncoder(w).Encode(peers)
}

func (a *API) handleCategory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ID       string `json:"id"`
		Category string `json:"category"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	a.clipboard.UpdateCategory(req.ID, req.Category)
	w.WriteHeader(http.StatusOK)
}

func (a *API) handleDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ID string `json:"id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	a.clipboard.Delete(req.ID)
	w.WriteHeader(http.StatusOK)
}

func (a *API) handleClear(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	a.clipboard.Clear()
	w.WriteHeader(http.StatusOK)
}

func (a *API) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	localPort, broadcastPort := a.discovery.GetPorts()
	config := map[string]interface{}{
		"apiPort":       a.GetPort(),
		"syncPort":      a.GetSyncPort(),
		"localPort":     localPort,
		"broadcastPort": broadcastPort,
	}
	json.NewEncoder(w).Encode(config)
}

func (a *API) handleUpdatePorts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		APIPort       *int `json:"apiPort"`
		SyncPort      *int `json:"syncPort"`
		BroadcastPort *int `json:"broadcastPort"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	a.mu.RLock()
	onUpdatePorts := a.onUpdatePorts
	a.mu.RUnlock()

	if onUpdatePorts != nil {
		if err := onUpdatePorts(req.SyncPort, req.APIPort, req.BroadcastPort); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	} else {
		if req.SyncPort != nil || req.BroadcastPort != nil {
			localPort, broadcastPort := a.discovery.GetPorts()
			if req.SyncPort != nil {
				localPort = *req.SyncPort
			}
			if req.BroadcastPort != nil {
				broadcastPort = *req.BroadcastPort
			}
			a.discovery.Restart(localPort, broadcastPort)
		}

		if req.APIPort != nil && *req.APIPort != a.GetPort() {
			if err := a.Restart(*req.APIPort); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "success",
		"message": "Ports updated successfully",
	})
}

func (a *API) handlePrivacyRules(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	switch r.Method {
	case "GET":
		rules := a.privacyMgr.GetRules()
		json.NewEncoder(w).Encode(rules)

	case "POST":
		var rule privacy.PrivacyRule
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := a.privacyMgr.AddRule(rule); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(rule)

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handlePrivacyRuleByID(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	id := r.URL.Path[len("/api/privacy/rules/"):]
	if id == "" {
		http.Error(w, "Rule ID required", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case "PUT":
		var updates map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := a.privacyMgr.UpdateRule(id, updates); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)

	case "DELETE":
		if err := a.privacyMgr.DeleteRule(id); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleClearPrivate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	a.clipboard.ClearPrivate()
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "success",
		"message": "Private content cleared",
	})
}

func (a *API) handlePrivacyStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	stats := map[string]interface{}{
		"privateCount": a.clipboard.GetPrivateCount(),
		"totalRules":   len(a.privacyMgr.GetRules()),
	}
	json.NewEncoder(w).Encode(stats)
}

func (a *API) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade error: %v", err)
		return
	}

	a.mu.Lock()
	a.clients[conn] = true
	a.mu.Unlock()

	log.Printf("WebSocket client connected")

	conn.SetCloseHandler(func(code int, text string) error {
		a.mu.Lock()
		delete(a.clients, conn)
		a.mu.Unlock()
		return nil
	})
}

func (a *API) GetPort() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.port
}

func (a *API) GetSyncPort() int {
	localPort, _ := a.discovery.GetPorts()
	return localPort
}
