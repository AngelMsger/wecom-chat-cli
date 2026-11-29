package config

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/angelmsger/wecom-chat-cli/internal/securefs"
	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
	"gopkg.in/yaml.v3"
)

const maxProfileBytes = 256 << 10

// Profile is the offline operator setup file created by `connect` and consumed
// by `serve`. It contains no secrets (Bot Secret lives in WECOM_CHAT_BOT_SECRET
// or the user credential store; webhook token lives in webhook.token_env) and
// materializes the exact same strict Policy, socket permissions, and broker.lock
// boundaries used by `broker serve` and `relay run`.
type Profile struct {
	Version          int               `yaml:"version" json:"version"`
	Context          string            `yaml:"context" json:"context"`
	BotID            string            `yaml:"bot_id" json:"bot_id"`
	Deployment       string            `yaml:"deployment" json:"deployment"`
	DataDir          string            `yaml:"data_dir,omitempty" json:"data_dir,omitempty"`
	ReplyMode        string            `yaml:"reply_mode" json:"reply_mode"`
	AllowedUsers     []string          `yaml:"allowed_users,omitempty" json:"allowed_users,omitempty"`
	AllowedGroups    []string          `yaml:"allowed_groups,omitempty" json:"allowed_groups,omitempty"`
	Templates        map[string]string `yaml:"templates,omitempty" json:"templates,omitempty"`
	TaskTTLSeconds   int               `yaml:"task_ttl_seconds,omitempty" json:"task_ttl_seconds,omitempty"`
	ReplyTTLSeconds  int               `yaml:"reply_ttl_seconds,omitempty" json:"reply_ttl_seconds,omitempty"`
	RetentionSeconds int               `yaml:"retention_seconds,omitempty" json:"retention_seconds,omitempty"`
	MaxEvents        int               `yaml:"max_events,omitempty" json:"max_events,omitempty"`
	PerUserPerMinute int               `yaml:"per_user_per_minute,omitempty" json:"per_user_per_minute,omitempty"`
	Webhook          ProfileWebhook    `yaml:"webhook,omitempty" json:"webhook,omitempty"`
}

type ProfileWebhook struct {
	URL                string `yaml:"url,omitempty" json:"url,omitempty"`
	TokenEnv           string `yaml:"token_env,omitempty" json:"token_env,omitempty"`
	DeliveryMode       string `yaml:"delivery_mode,omitempty" json:"delivery_mode,omitempty"`
	BatchWindowSeconds int    `yaml:"batch_window_seconds,omitempty" json:"batch_window_seconds,omitempty"`
	BatchSize          int    `yaml:"batch_size,omitempty" json:"batch_size,omitempty"`
	QueueLimit         int    `yaml:"queue_limit,omitempty" json:"queue_limit,omitempty"`
	MinDeliverySeconds *int   `yaml:"min_delivery_interval_seconds,omitempty" json:"min_delivery_interval_seconds,omitempty"`
	TimeoutSeconds     int    `yaml:"timeout_seconds,omitempty" json:"timeout_seconds,omitempty"`
	RetryLimit         *int   `yaml:"retry_limit,omitempty" json:"retry_limit,omitempty"`
	ScanRetryLimit     *int   `yaml:"scan_retry_limit,omitempty" json:"scan_retry_limit,omitempty"`
	DeliveryRetryLimit *int   `yaml:"delivery_retry_limit,omitempty" json:"delivery_retry_limit,omitempty"`
	RetryBaseSeconds   int    `yaml:"retry_base_seconds,omitempty" json:"retry_base_seconds,omitempty"`
	ProxyURL           string `yaml:"proxy_url,omitempty" json:"proxy_url,omitempty"`
}

func ProfilePath(dir string) string { return filepath.Join(dir, "profile.yaml") }
func PolicyPath(dir string) string  { return filepath.Join(dir, "broker.json") }
func RelayPath(dir string) string   { return filepath.Join(dir, "relay.json") }

func DefaultProfile(botID, deployment string) Profile {
	if deployment == "" {
		deployment = "support"
	}
	ctx := strings.ToLower(strings.TrimSpace(deployment))
	if !ValidContextName(ctx) {
		ctx = "default"
	}
	ex := Example()
	return Profile{
		Version:          1,
		Context:          ctx,
		BotID:            botID,
		Deployment:       deployment,
		ReplyMode:        ex.ReplyMode,
		AllowedUsers:     []string{},
		AllowedGroups:    []string{},
		Templates:        map[string]string{},
		TaskTTLSeconds:   ex.TaskTTLSeconds,
		ReplyTTLSeconds:  ex.ReplyTTLSeconds,
		RetentionSeconds: ex.RetentionSeconds,
		MaxEvents:        ex.MaxEvents,
		PerUserPerMinute: ex.PerUserPerMinute,
	}
}

func (p Profile) WithDefaults() Profile {
	d := DefaultProfile(p.BotID, p.Deployment)
	if p.Version == 0 {
		p.Version = 1
	}
	if p.Deployment == "" {
		p.Deployment = d.Deployment
	}
	if p.Context == "" {
		p.Context = d.Context
	}
	if p.ReplyMode == "" {
		p.ReplyMode = d.ReplyMode
	}
	if p.AllowedUsers == nil {
		p.AllowedUsers = []string{}
	}
	if p.AllowedGroups == nil {
		p.AllowedGroups = []string{}
	}
	if p.Templates == nil {
		p.Templates = map[string]string{}
	}
	if p.TaskTTLSeconds == 0 {
		p.TaskTTLSeconds = d.TaskTTLSeconds
	}
	if p.ReplyTTLSeconds == 0 {
		p.ReplyTTLSeconds = d.ReplyTTLSeconds
	}
	if p.RetentionSeconds == 0 {
		p.RetentionSeconds = d.RetentionSeconds
	}
	if p.MaxEvents == 0 {
		p.MaxEvents = d.MaxEvents
	}
	if p.PerUserPerMinute == 0 {
		p.PerUserPerMinute = d.PerUserPerMinute
	}
	return p
}

func (p Profile) EffectiveDataDir(configDir string) string {
	if strings.TrimSpace(p.DataDir) != "" {
		return filepath.Clean(strings.TrimSpace(p.DataDir))
	}
	return filepath.Join(configDir, "data")
}

// ProfileSocketPaths derives distinct agent and operator socket paths within
// the 100-byte sockaddr_un limit while keeping them in separate directories.
func ProfileSocketPaths(dataDir string) (agentSock, operatorSock string, err error) {
	agentSock = filepath.Join(dataDir, "agent", "bridge.sock")
	operatorSock = filepath.Join(dataDir, "operator", "bridge.sock")
	if len(agentSock) <= 100 && len(operatorSock) <= 100 {
		return agentSock, operatorSock, nil
	}
	tmp := os.TempDir()
	if resolved, evalErr := filepath.EvalSymlinks(tmp); evalErr == nil {
		tmp = resolved
	}
	sum := sha256.Sum256([]byte(dataDir))
	base := filepath.Join(tmp, "wchat-"+hex.EncodeToString(sum[:4]))
	agentSock = filepath.Join(base, "a", "b.sock")
	operatorSock = filepath.Join(base, "o", "b.sock")
	if len(agentSock) > 100 || len(operatorSock) > 100 {
		return "", "", e.New(e.CategoryConfig, "SOCKET_PATH_LIMIT", "Derived Unix socket path exceeds the 100-byte OS limit; pass a shorter --data-dir.")
	}
	return agentSock, operatorSock, nil
}

// BuildPolicy constructs the strict Policy materialized from Profile.
func (p Profile) BuildPolicy(configDir string) (Policy, error) {
	p = p.WithDefaults()
	if p.Version != 1 || !ValidContextName(p.Context) {
		return Policy{}, e.New(e.CategoryConfig, "PROFILE_INVALID", "Profile requires version 1 and a valid lowercase context name.")
	}
	dataDir := p.EffectiveDataDir(configDir)
	if !filepath.IsAbs(dataDir) {
		abs, err := filepath.Abs(dataDir)
		if err != nil {
			return Policy{}, e.New(e.CategoryConfig, "PROFILE_INVALID", "Invalid profile data directory.")
		}
		dataDir = abs
	}
	if resolved, err := filepath.EvalSymlinks(dataDir); err == nil {
		dataDir = resolved
	}
	agentSock, operatorSock, err := ProfileSocketPaths(dataDir)
	if err != nil {
		return Policy{}, err
	}
	pol := Policy{
		Version:          2,
		Deployment:       p.Deployment,
		BotID:            p.BotID,
		StateDir:         filepath.Join(dataDir, "state"),
		AgentSocket:      agentSock,
		OperatorSocket:   operatorSock,
		AllowedUsers:     p.AllowedUsers,
		AllowedGroups:    p.AllowedGroups,
		ReplyMode:        p.ReplyMode,
		Templates:        p.Templates,
		TaskTTLSeconds:   p.TaskTTLSeconds,
		ReplyTTLSeconds:  p.ReplyTTLSeconds,
		RetentionSeconds: p.RetentionSeconds,
		MaxEvents:        p.MaxEvents,
		PerUserPerMinute: p.PerUserPerMinute,
	}
	if err := pol.Validate(); err != nil {
		return Policy{}, err
	}
	return pol, nil
}

func LoadProfile(dir string) (Profile, bool, error) {
	var p Profile
	path := ProfilePath(dir)
	raw, err := securefs.ReadPrivate(path, maxProfileBytes, false)
	if err != nil {
		if os.IsNotExist(err) {
			return p, false, nil
		}
		return p, false, err
	}
	if err := yaml.Unmarshal(raw, &p); err != nil {
		return p, false, e.New(e.CategoryConfig, "PROFILE_INVALID", "Could not parse profile.yaml.")
	}
	p = p.WithDefaults()
	if _, err := p.BuildPolicy(dir); err != nil {
		return p, false, err
	}
	return p, true, nil
}

func SaveProfile(dir string, p Profile) error {
	p = p.WithDefaults()
	resolved, err := securefs.EnsurePrivateDir(dir)
	if err != nil {
		return err
	}
	if _, err := p.BuildPolicy(resolved); err != nil {
		return err
	}
	data, err := yaml.Marshal(p)
	if err != nil || len(data) > maxProfileBytes {
		return e.New(e.CategoryConfig, "PROFILE_INVALID", "Profile exceeds size limit.")
	}
	return securefs.WriteAtomic(ProfilePath(resolved), data)
}
