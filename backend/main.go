package main

import (
	"clip-sync/api"
	"clip-sync/clipboard"
	"clip-sync/network"
	"clip-sync/privacy"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/google/uuid"
)

const (
	defaultSyncPort      = 9527
	defaultAPIPort       = 9528
	defaultBroadcastPort = 9529
	defaultPassword      = "clip-sync-default-key"
	defaultMaxHistory    = 100
)

type Config struct {
	SyncPort      int    `json:"syncPort"`
	APIPort       int    `json:"apiPort"`
	BroadcastPort int    `json:"broadcastPort"`
	Password      string `json:"password"`
	MaxHistory    int    `json:"maxHistory"`
}

type App struct {
	mu           sync.RWMutex
	config       Config
	configPath   string
	privacyPath  string
	clipListener *clipboard.Listener
	discovery    *network.Discovery
	syncServer   *network.SyncServer
	apiServer    *api.API
	privacyMgr   *privacy.PrivacyManager
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Println("Starting Clip-Sync Service...")

	app := &App{
		configPath:  getConfigPath(),
		privacyPath: getPrivacyPath(),
	}

	app.loadConfig()

	deviceID := getDeviceID()
	deviceName := getDeviceName()

	log.Printf("Device ID: %s", deviceID)
	log.Printf("Device Name: %s", deviceName)
	log.Printf("Config loaded: syncPort=%d, apiPort=%d, broadcastPort=%d",
		app.config.SyncPort, app.config.APIPort, app.config.BroadcastPort)

	app.privacyMgr = privacy.NewPrivacyManager(getPrivacyRulesPath())
	app.clipListener = clipboard.NewListener(app.config.MaxHistory, app.privacyPath)
	app.clipListener.SetPrivacyChecker(app.privacyMgr)
	
	app.discovery = network.NewDiscovery(deviceID, deviceName, app.config.SyncPort, app.config.BroadcastPort)
	app.syncServer = network.NewSyncServer(app.config.SyncPort, app.config.Password, app.clipListener, app.discovery)
	app.apiServer = api.NewAPI(app.config.APIPort, app.clipListener, app.discovery, app.privacyMgr)

	app.apiServer.OnUpdatePorts(func(syncPort, apiPort, broadcastPort *int) error {
		return app.updatePorts(syncPort, apiPort, broadcastPort)
	})

	app.clipListener.OnNew(func(content clipboard.ClipboardContent) {
		if content.IsPrivate {
			log.Printf("Private content detected, rules: %v", content.PrivateRules)
		} else {
			log.Printf("New clipboard content detected: %s", truncate(content.Text, 50))
		}
		app.syncServer.Broadcast(content)
		app.apiServer.BroadcastUpdate(content)
	})

	app.discovery.OnPeerJoin(func(peer network.PeerInfo) {
		log.Printf("New peer discovered: %s (%s:%d)", peer.Name, peer.IP, peer.Port)
	})

	app.clipListener.Start()
	app.discovery.Start()

	if err := app.syncServer.Start(); err != nil {
		log.Fatalf("Failed to start sync server: %v", err)
	}

	if err := app.apiServer.Start(); err != nil {
		log.Fatalf("Failed to start API server: %v", err)
	}

	log.Println("Clip-Sync Service started successfully!")
	log.Printf("  Sync Port: %d", app.config.SyncPort)
	log.Printf("  API Port: %d", app.config.APIPort)
	log.Printf("  Broadcast Port: %d", app.config.BroadcastPort)

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigChan

	log.Printf("Received signal %v, shutting down...", sig)
	app.shutdown()
	log.Println("Clip-Sync Service stopped.")
}

func (a *App) shutdown() {
	a.clipListener.Stop()
	a.discovery.Stop()
	a.syncServer.Stop()
	a.apiServer.Stop()
}

func (a *App) loadConfig() {
	a.config = Config{
		SyncPort:      defaultSyncPort,
		APIPort:       defaultAPIPort,
		BroadcastPort: defaultBroadcastPort,
		Password:      defaultPassword,
		MaxHistory:    defaultMaxHistory,
	}

	data, err := os.ReadFile(a.configPath)
	if err != nil {
		log.Printf("No config file found, using defaults: %v", err)
		return
	}

	var savedConfig Config
	if err := json.Unmarshal(data, &savedConfig); err != nil {
		log.Printf("Failed to parse config file, using defaults: %v", err)
		return
	}

	if savedConfig.SyncPort > 0 {
		a.config.SyncPort = savedConfig.SyncPort
	}
	if savedConfig.APIPort > 0 {
		a.config.APIPort = savedConfig.APIPort
	}
	if savedConfig.BroadcastPort > 0 {
		a.config.BroadcastPort = savedConfig.BroadcastPort
	}
	if savedConfig.Password != "" {
		a.config.Password = savedConfig.Password
	}
	if savedConfig.MaxHistory > 0 {
		a.config.MaxHistory = savedConfig.MaxHistory
	}

	log.Println("Configuration loaded from file")
}

func (a *App) saveConfig() error {
	data, err := json.MarshalIndent(a.config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	dir := filepath.Dir(a.configPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	if err := os.WriteFile(a.configPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}

	log.Println("Configuration saved to file")
	return nil
}

func (a *App) updatePorts(syncPort, apiPort, broadcastPort *int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	changed := false

	if syncPort != nil && *syncPort != a.config.SyncPort && *syncPort > 0 {
		a.config.SyncPort = *syncPort
		changed = true
	}

	if apiPort != nil && *apiPort != a.config.APIPort && *apiPort > 0 {
		a.config.APIPort = *apiPort
		changed = true
	}

	if broadcastPort != nil && *broadcastPort != a.config.BroadcastPort && *broadcastPort > 0 {
		a.config.BroadcastPort = *broadcastPort
		changed = true
	}

	if !changed {
		return nil
	}

	if syncPort != nil {
		if err := a.syncServer.Restart(a.config.SyncPort); err != nil {
			log.Printf("Failed to restart sync server: %v", err)
			return err
		}
	}

	if broadcastPort != nil || syncPort != nil {
		if err := a.discovery.Restart(a.config.SyncPort, a.config.BroadcastPort); err != nil {
			log.Printf("Failed to restart discovery: %v", err)
			return err
		}
	}

	if apiPort != nil {
		if err := a.apiServer.Restart(a.config.APIPort); err != nil {
			log.Printf("Failed to restart API server: %v", err)
			return err
		}
	}

	if err := a.saveConfig(); err != nil {
		log.Printf("Failed to save config: %v", err)
	}

	return nil
}

func getConfigPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "clip-sync-config.json"
	}
	return filepath.Join(homeDir, ".clip-sync", "config.json")
}

func getPrivacyPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "clip-sync-private.json"
	}
	return filepath.Join(homeDir, ".clip-sync", "private.json")
}

func getPrivacyRulesPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "privacy-rules.json"
	}
	return filepath.Join(homeDir, ".clip-sync", "privacy-rules.json")
}

func getDeviceID() string {
	hostname, err := os.Hostname()
	if err != nil {
		return uuid.New().String()
	}
	return fmt.Sprintf("%s-%s", hostname, uuid.New().String()[:8])
}

func getDeviceName() string {
	hostname, err := os.Hostname()
	if err != nil {
		return "Unknown"
	}
	return hostname
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
