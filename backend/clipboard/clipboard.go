package clipboard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/atotto/clipboard"
)

type ClipboardContent struct {
	ID             string   `json:"id"`
	Type           string   `json:"type"`
	Text           string   `json:"text,omitempty"`
	Category       string   `json:"category"`
	Timestamp      time.Time `json:"timestamp"`
	Source         string   `json:"source"`
	IsPrivate      bool     `json:"isPrivate"`
	PrivateRules   []string `json:"privateRules,omitempty"`
	MaskedText     string   `json:"maskedText,omitempty"`
}

type PrivacyChecker interface {
	CheckContent(text string) (bool, []string)
	MaskText(text string) string
}

type Listener struct {
	mu             sync.RWMutex
	history        []ClipboardContent
	onNew          func(ClipboardContent)
	lastText       string
	stop           chan struct{}
	maxHistory     int
	privacyChecker PrivacyChecker
	storagePath    string
}

func NewListener(maxHistory int, storagePath string) *Listener {
	if maxHistory <= 0 {
		maxHistory = 100
	}
	return &Listener{
		history:     make([]ClipboardContent, 0, maxHistory),
		maxHistory:  maxHistory,
		stop:        make(chan struct{}),
		storagePath: storagePath,
	}
}

func (l *Listener) SetPrivacyChecker(checker PrivacyChecker) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.privacyChecker = checker
}

func (l *Listener) OnNew(fn func(ClipboardContent)) {
	l.onNew = fn
}

func (l *Listener) Start() {
	l.loadFromStorage()
	
	ticker := time.NewTicker(500 * time.Millisecond)
	go func() {
		for {
			select {
			case <-ticker.C:
				l.checkClipboard()
			case <-l.stop:
				ticker.Stop()
				return
			}
		}
	}()
}

func (l *Listener) Stop() {
	close(l.stop)
	l.saveToStorage()
}

func (l *Listener) checkClipboard() {
	text, err := clipboard.ReadAll()
	if err != nil {
		return
	}

	l.mu.RLock()
	lastText := l.lastText
	l.mu.RUnlock()

	if text != "" && text != lastText {
		content := ClipboardContent{
			ID:        generateID(),
			Type:      "text",
			Text:      text,
			Category:  "uncategorized",
			Timestamp: time.Now(),
			Source:    "local",
		}

		l.mu.RLock()
		checker := l.privacyChecker
		l.mu.RUnlock()

		if checker != nil {
			isPrivate, rules := checker.CheckContent(text)
			if isPrivate {
				content.IsPrivate = true
				content.PrivateRules = rules
				content.MaskedText = checker.MaskText(text)
				content.Category = "private"
			}
		}

		l.mu.Lock()
		l.history = append([]ClipboardContent{content}, l.history...)
		if len(l.history) > l.maxHistory {
			l.history = l.history[:l.maxHistory]
		}
		l.lastText = text
		l.mu.Unlock()

		if content.IsPrivate {
			l.saveToStorage()
		}

		if l.onNew != nil {
			l.onNew(content)
		}
	}
}

func (l *Listener) GetHistory() []ClipboardContent {
	l.mu.RLock()
	defer l.mu.RUnlock()
	result := make([]ClipboardContent, len(l.history))
	copy(result, l.history)
	return result
}

func (l *Listener) AddRemote(content ClipboardContent) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.history = append([]ClipboardContent{content}, l.history...)
	if len(l.history) > l.maxHistory {
		l.history = l.history[:l.maxHistory]
	}

	if content.Type == "text" && !content.IsPrivate {
		l.lastText = content.Text
		clipboard.WriteAll(content.Text)
	}
}

func (l *Listener) UpdateCategory(id string, category string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	for i := range l.history {
		if l.history[i].ID == id {
			l.history[i].Category = category
			return nil
		}
	}
	return nil
}

func (l *Listener) Delete(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	for i := range l.history {
		if l.history[i].ID == id {
			l.history = append(l.history[:i], l.history[i+1:]...)
			l.saveToStorage()
			return
		}
	}
}

func (l *Listener) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.history = l.history[:0]
	l.lastText = ""
	l.clearStorage()
}

func (l *Listener) ClearPrivate() {
	l.mu.Lock()
	defer l.mu.Unlock()

	newHistory := make([]ClipboardContent, 0, len(l.history))
	for _, item := range l.history {
		if !item.IsPrivate {
			newHistory = append(newHistory, item)
		}
	}
	l.history = newHistory
	l.saveToStorage()
}

func (l *Listener) GetPrivateCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()

	count := 0
	for _, item := range l.history {
		if item.IsPrivate {
			count++
		}
	}
	return count
}

func (l *Listener) saveToStorage() {
	if l.storagePath == "" {
		return
	}

	dir := filepath.Dir(l.storagePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return
	}

	l.mu.RLock()
	privateItems := make([]ClipboardContent, 0)
	for _, item := range l.history {
		if item.IsPrivate {
			privateItems = append(privateItems, item)
		}
	}
	l.mu.RUnlock()

	data, err := json.Marshal(privateItems)
	if err != nil {
		return
	}

	os.WriteFile(l.storagePath, data, 0600)
}

func (l *Listener) loadFromStorage() {
	if l.storagePath == "" {
		return
	}

	data, err := os.ReadFile(l.storagePath)
	if err != nil {
		return
	}

	var privateItems []ClipboardContent
	if err := json.Unmarshal(data, &privateItems); err != nil {
		return
	}

	l.mu.Lock()
	for _, item := range privateItems {
		exists := false
		for _, existing := range l.history {
			if existing.ID == item.ID {
				exists = true
				break
			}
		}
		if !exists {
			l.history = append(l.history, item)
		}
	}
	l.mu.Unlock()
}

func (l *Listener) clearStorage() {
	if l.storagePath == "" {
		return
	}
	os.Remove(l.storagePath)
}

func generateID() string {
	return time.Now().Format("20060102150405") + "-" + randomString(6)
}

func randomString(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[time.Now().UnixNano()%int64(len(letters))]
		time.Sleep(1 * time.Nanosecond)
	}
	return string(b)
}
