package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	kit "github.com/angelmsger/agent-cli-kit/config"
	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
)

// ServerOrigin is the canonical HTTPS service identity for WeCom smart-bot
// contexts (the broker's fixed WebSocket transport uses aibot.Endpoint).
const ServerOrigin = "https://openws.work.weixin.qq.com"

// ClientContext stores non-secret local connection coordinates for one Chat
// broker endpoint. Authority still belongs exclusively to the Unix socket and
// operator policy, never to context names or client configuration.
type ClientContext struct {
	Name       string `yaml:"name" json:"name" config:"name"`
	Server     string `yaml:"server" json:"server" config:"server"`
	Socket     string `yaml:"socket" json:"socket" config:"socket"`
	BotID      string `yaml:"bot_id" json:"bot_id" config:"bot_id"`
	Deployment string `yaml:"deployment" json:"deployment" config:"deployment"`
}

type ClientDefaults struct{}

type ClientFile struct {
	Current  string          `yaml:"current_context" json:"current_context"`
	Contexts []ClientContext `yaml:"contexts" json:"contexts"`
}

var contextName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func ValidContextName(name string) bool { return contextName.MatchString(name) }

func init() {
	kit.Register(&kit.Schema{
		Fields: []kit.Field{
			{Key: kit.KeyServer, Default: ServerOrigin, Service: true},
			{Key: kit.KeyAuthScheme, Default: "broker"},
			{Key: "socket", Env: []string{"WECOM_CHAT_SOCKET"}, Service: true},
			{Key: "bot_id", Env: []string{"WECOM_CHAT_BOT_ID"}, Service: true},
			{Key: "deployment", Env: []string{"WECOM_CHAT_DEPLOYMENT"}, Service: true},
		},
		Paths: kit.Paths{Dir: ".angelmsger/wecom-chat", File: "config.yaml"},
		Words: kit.Words{
			App:          "wecom-chat-cli",
			ContextFlag:  "--use-context",
			ContextEnv:   "WECOM_CHAT_CONTEXT",
			NoHintEnv:    "WECOM_CHAT_NO_CONTEXT_HINT",
			ListContexts: "config get-contexts",
			UseContext:   "config use-context",
			SetContext:   "config set-context",
			AuthGuide:    "auth guide",
			AuthLogin:    "status",
		},
		Schemes: []string{"broker"},
		Validate: func(v kit.Values) error {
			if v[kit.KeyServer] != ServerOrigin || !validSocket(v["socket"]) || !ID(v["bot_id"]) || !ID(v["deployment"]) {
				return e.New(e.CategoryConfig, "BAD_CONTEXT", "A context requires a canonical socket path (<=100 bytes), valid bot_id, and valid deployment; the upstream host is fixed.")
			}
			return nil
		},
	})
}

func validSocket(s string) bool {
	return filepath.IsAbs(s) && filepath.Clean(s) == s && len(s) <= 100 && !strings.ContainsAny(s, "\r\n\x00")
}

func ClientDir(override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	if v := os.Getenv("WECOM_CHAT_CONFIG"); v != "" {
		return filepath.Abs(v)
	}
	return kit.ResolveDir()
}

func ReadClients(dir string) (ClientFile, error) {
	var f ClientFile
	if _, err := kit.ReadFile(dir, &f); err != nil {
		return f, e.New(e.CategoryConfig, "CONFIG_READ", "Cannot read the client context file.")
	}
	seen := map[string]bool{}
	for _, c := range f.Contexts {
		if !ValidContextName(c.Name) || seen[strings.ToLower(c.Name)] {
			return f, e.New(e.CategoryConfig, "BAD_CONTEXT", "Context names must be unique lowercase identifiers.")
		}
		seen[c.Name] = true
		if err := kit.ValidateService(kit.StoredContext(c, ClientDefaults{})); err != nil {
			return f, err
		}
	}
	return f, nil
}

func (f ClientFile) Kit() kit.File[ClientContext, ClientDefaults] {
	return kit.File[ClientContext, ClientDefaults]{CurrentContext: f.Current, Contexts: f.Contexts}
}

func FromKit(f kit.File[ClientContext, ClientDefaults]) ClientFile {
	return ClientFile{Current: f.CurrentContext, Contexts: f.Contexts}
}

func SaveClients(dir string, f ClientFile) error {
	if err := kit.WriteFile(dir, f); err != nil {
		return e.New(e.CategoryConfig, "CONFIG_WRITE", "Cannot atomically save client contexts.")
	}
	return nil
}

func ResolveClient(dir, name string, flags kit.Values, setup bool) (ClientFile, *kit.Resolved, error) {
	f, err := ReadClients(dir)
	if err != nil {
		return f, nil, err
	}
	// A project's .env is untrusted input, so it cannot silently select a socket.
	r, err := kit.Load(f.Kit(), kit.LoadOptions{Context: name, Flags: flags, Setup: setup, DotenvPath: os.DevNull})
	return f, r, err
}
