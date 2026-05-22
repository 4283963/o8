package privacy

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

type PrivacyRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Pattern     string `json:"pattern"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	BuiltIn     bool   `json:"builtIn"`
	CreatedAt   int64  `json:"createdAt"`
}

type PrivacyManager struct {
	mu       sync.RWMutex
	rules    []PrivacyRule
	compiled map[string]*regexp.Regexp
	configPath string
}

var defaultRules = []PrivacyRule{
	{
		ID:          "bank-card",
		Name:        "银行卡号",
		Pattern:     `\b([1-9]{1}\d{14,18})\b`,
		Description: "匹配 15-19 位银行卡号",
		Enabled:     true,
		BuiltIn:     true,
		CreatedAt:   time.Now().Unix(),
	},
	{
		ID:          "id-card",
		Name:        "身份证号",
		Pattern:     `\b([1-9]\d{5}(18|19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dXx])\b`,
		Description: "匹配 18 位中国身份证号",
		Enabled:     true,
		BuiltIn:     true,
		CreatedAt:   time.Now().Unix(),
	},
	{
		ID:          "phone",
		Name:        "手机号码",
		Pattern:     `\b(1[3-9]\d{9})\b`,
		Description: "匹配 11 位中国手机号",
		Enabled:     true,
		BuiltIn:     true,
		CreatedAt:   time.Now().Unix(),
	},
	{
		ID:          "email",
		Name:        "邮箱地址",
		Pattern:     `\b([a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,})\b`,
		Description: "匹配邮箱地址",
		Enabled:     false,
		BuiltIn:     true,
		CreatedAt:   time.Now().Unix(),
	},
	{
		ID:          "password",
		Name:        "密码字段",
		Pattern:     `(?i)(password|passwd|pwd|pass)\s*[:=]\s*\S+`,
		Description: "匹配 password=xxx 格式",
		Enabled:     true,
		BuiltIn:     true,
		CreatedAt:   time.Now().Unix(),
	},
	{
		ID:          "api-key",
		Name:        "API Key",
		Pattern:     `(?i)(api[_-]?key|secret[_-]?key|access[_-]?key)\s*[:=]\s*[\w-]+`,
		Description: "匹配 API Key 格式",
		Enabled:     true,
		BuiltIn:     true,
		CreatedAt:   time.Now().Unix(),
	},
}

func NewPrivacyManager(configPath string) *PrivacyManager {
	pm := &PrivacyManager{
		rules:      make([]PrivacyRule, 0),
		compiled:   make(map[string]*regexp.Regexp),
		configPath: configPath,
	}

	pm.loadRules()
	return pm
}

func (pm *PrivacyManager) loadRules() {
	pm.rules = make([]PrivacyRule, len(defaultRules))
	copy(pm.rules, defaultRules)

	if pm.configPath != "" {
		if data, err := os.ReadFile(pm.configPath); err == nil {
			var savedRules []PrivacyRule
			if err := json.Unmarshal(data, &savedRules); err == nil && len(savedRules) > 0 {
				pm.rules = savedRules
			}
		}
	}

	pm.recompile()
}

func (pm *PrivacyManager) saveRules() error {
	if pm.configPath == "" {
		return nil
	}

	dir := filepath.Dir(pm.configPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(pm.rules, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(pm.configPath, data, 0644)
}

func (pm *PrivacyManager) recompile() {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	pm.compiled = make(map[string]*regexp.Regexp)
	for _, rule := range pm.rules {
		if !rule.Enabled {
			continue
		}
		re, err := regexp.Compile(rule.Pattern)
		if err != nil {
			log.Printf("Failed to compile privacy rule '%s': %v", rule.Name, err)
			continue
		}
		pm.compiled[rule.ID] = re
	}
}

func (pm *PrivacyManager) CheckContent(text string) (bool, []string) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	var matchedRuleNames []string
	for _, rule := range pm.rules {
		if !rule.Enabled {
			continue
		}
		re, ok := pm.compiled[rule.ID]
		if !ok {
			continue
		}
		if re.MatchString(text) {
			matchedRuleNames = append(matchedRuleNames, rule.Name)
		}
	}
	return len(matchedRuleNames) > 0, matchedRuleNames
}

func (pm *PrivacyManager) CheckContentDetailed(text string) (bool, []PrivacyRule) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	var matchedRules []PrivacyRule
	for _, rule := range pm.rules {
		if !rule.Enabled {
			continue
		}
		re, ok := pm.compiled[rule.ID]
		if !ok {
			continue
		}
		if re.MatchString(text) {
			matchedRules = append(matchedRules, rule)
		}
	}
	return len(matchedRules) > 0, matchedRules
}

func (pm *PrivacyManager) MaskText(text string) string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	masked := text
	for _, rule := range pm.rules {
		if !rule.Enabled {
			continue
		}
		re, ok := pm.compiled[rule.ID]
		if !ok {
			continue
		}
		masked = re.ReplaceAllStringFunc(masked, func(match string) string {
			if len(match) <= 4 {
				return "****"
			}
			if len(match) <= 8 {
				return match[:2] + "****" + match[len(match)-2:]
			}
			return match[:4] + "****" + match[len(match)-4:]
		})
	}
	return masked
}

func (pm *PrivacyManager) GetRules() []PrivacyRule {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	result := make([]PrivacyRule, len(pm.rules))
	copy(result, pm.rules)
	return result
}

func (pm *PrivacyManager) AddRule(rule PrivacyRule) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	rule.ID = generateRuleID()
	rule.CreatedAt = time.Now().Unix()
	rule.BuiltIn = false

	re, err := regexp.Compile(rule.Pattern)
	if err != nil {
		return err
	}

	pm.rules = append(pm.rules, rule)
	if rule.Enabled {
		pm.compiled[rule.ID] = re
	}

	return pm.saveRules()
}

func (pm *PrivacyManager) UpdateRule(id string, updates map[string]interface{}) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	for i := range pm.rules {
		if pm.rules[i].ID == id {
			if name, ok := updates["name"].(string); ok {
				pm.rules[i].Name = name
			}
			if pattern, ok := updates["pattern"].(string); ok {
				pm.rules[i].Pattern = pattern
			}
			if description, ok := updates["description"].(string); ok {
				pm.rules[i].Description = description
			}
			if enabled, ok := updates["enabled"].(bool); ok {
				pm.rules[i].Enabled = enabled
			}

			pm.recompile()
			return pm.saveRules()
		}
	}
	return nil
}

func (pm *PrivacyManager) DeleteRule(id string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	for i, rule := range pm.rules {
		if rule.ID == id {
			if rule.BuiltIn {
				return nil
			}
			pm.rules = append(pm.rules[:i], pm.rules[i+1:]...)
			delete(pm.compiled, id)
			return pm.saveRules()
		}
	}
	return nil
}

func (pm *PrivacyManager) ToggleRule(id string, enabled bool) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	for i := range pm.rules {
		if pm.rules[i].ID == id {
			pm.rules[i].Enabled = enabled
			pm.recompile()
			return pm.saveRules()
		}
	}
	return nil
}

func generateRuleID() string {
	return fmt.Sprintf("custom-%d", time.Now().UnixNano())
}
