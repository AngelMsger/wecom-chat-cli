package config

import (
	"os"
	"path/filepath"
	"testing"

	kit "github.com/angelmsger/agent-cli-kit/config"
)

func TestClientContextsSaveLoadAndResolve(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f := ClientFile{
		Current: "support",
		Contexts: []ClientContext{{
			Name:       "support",
			Server:     ServerOrigin,
			Socket:     "/run/wecom-chat-operator/bridge.sock",
			BotID:      "bot-1",
			Deployment: "support",
		}},
	}
	if err := SaveClients(dir, f); err != nil {
		t.Fatalf("SaveClients failed: %v", err)
	}
	loaded, res, err := ResolveClient(dir, "", kit.Values{}, false)
	if err != nil {
		t.Fatalf("ResolveClient failed: %v", err)
	}
	if loaded.Current != "support" || res.ActiveContext != "support" || res.Values["bot_id"] != "bot-1" || res.Values["deployment"] != "support" {
		t.Fatalf("unexpected resolved context: loaded=%+v res=%+v", loaded, res)
	}
}

func TestProfileSaveLoadAndBuildPolicy(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	p := DefaultProfile("bot-chat", "ops")
	p.AllowedUsers = []string{"alice"}
	p.ReplyMode = "review"
	if err := SaveProfile(dir, p); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}
	loaded, exists, err := LoadProfile(dir)
	if err != nil || !exists {
		t.Fatalf("LoadProfile failed: exists=%v err=%v", exists, err)
	}
	pol, err := loaded.BuildPolicy(dir)
	if err != nil {
		t.Fatalf("BuildPolicy failed: %v", err)
	}
	if pol.Version != 2 || pol.BotID != "bot-chat" || pol.Deployment != "ops" || filepath.Dir(pol.AgentSocket) == filepath.Dir(pol.OperatorSocket) {
		t.Fatalf("unexpected built policy: %+v", pol)
	}
}
