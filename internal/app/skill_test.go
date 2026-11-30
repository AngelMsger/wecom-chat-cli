package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelmsger/agent-cli-kit/skill"
	"github.com/angelmsger/wecom-chat-cli/skills"
)

func skillHome(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	for _, name := range []string{"WECOM_CHAT_TASK_TOKEN", "WECOM_CHAT_SOCKET", "WECOM_CHAT_CONTEXT", skillLoadedEnv} {
		t.Setenv(name, "")
	}
	return dir
}

func skillCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, diag bytes.Buffer
	code := Execute(context.Background(), args, strings.NewReader(""), &out, &diag)
	return code, out.String(), diag.String()
}

func TestSkillInstallDefaultUpgrade(t *testing.T) {
	home := skillHome(t)
	old := []byte("<!-- version: 0.5.0 -->\npreviously installed guide")
	for _, host := range []string{".codex", ".cursor"} {
		dir := filepath.Join(home, host, "skills", skillName)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), old, 0644); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(home, ".codex", "skills", skillName)
	file := filepath.Join(dir, "SKILL.md")
	notes := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(notes, []byte("personal"), 0644); err != nil {
		t.Fatal(err)
	}
	code, out, diag := skillCLI(t, "skill", "install", "--dry-run")
	if code != 0 || strings.Count(out, `"status": "planned"`) != 2 {
		t.Fatal(code, out, diag)
	}
	if raw, err := os.ReadFile(file); err != nil || !bytes.Equal(raw, old) {
		t.Fatal("preview changed the installed guide", err)
	}
	code, out, diag = skillCLI(t, "skill", "install")
	if code != 0 || strings.Count(out, `"alignment": "current"`) != 2 {
		t.Fatal(code, out, diag)
	}
	for _, host := range []string{".codex", ".cursor"} {
		b, err := os.ReadFile(filepath.Join(home, host, "skills", skillName, "SKILL.md"))
		if err != nil || string(b) != skills.Document {
			t.Fatal(host, err)
		}
	}
	if b, err := os.ReadFile(notes); err != nil || string(b) != "personal" {
		t.Fatal("changed adjacent file", err)
	}
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	code, _, diag = skillCLI(t, "skill", "install")
	again, err := os.Stat(file)
	if code != 0 || err != nil || !os.SameFile(st, again) || !st.ModTime().Equal(again.ModTime()) {
		t.Fatal("identical install rewrote the guide", err, diag)
	}
	version := skill.Version([]byte(skills.Document))
	if version == "(unknown)" {
		t.Fatal("unreadable embedded version marker")
	}
	for _, tc := range []struct {
		loaded, status string
		steps          int
	}{{"", "not_loaded", 1}, {"0.5.0", "outdated", 1}, {version, "current", 0}} {
		t.Setenv(skillLoadedEnv, tc.loaded)
		code, out, diag = skillCLI(t, "skill", "status")
		var result struct {
			Version string   `json:"embedded_version"`
			Loaded  string   `json:"loaded_status"`
			Steps   []string `json:"next_steps"`
		}
		if code != 0 || json.Unmarshal([]byte(out), &result) != nil || result.Version != version || result.Loaded != tc.status || len(result.Steps) != tc.steps {
			t.Fatal(code, out, diag)
		}
	}
	code, out, diag = skillCLI(t, "skill", "show")
	if code != 0 || out != skills.Document {
		t.Fatal("show differs from installed copy", code, diag)
	}
}

func TestSkillDestinationsAndGuards(t *testing.T) {
	base := skillHome(t)
	t.Chdir(base)
	for _, args := range [][]string{{"skill", "install"}, {"skill", "install", "--dir", base, "--agent", "codex"}, {"skill", "install", "--dir", base, "--project"}, {"skill", "install", "--agent", "no-such-agent"}} {
		code, _, _ := skillCLI(t, args...)
		if code == 0 {
			t.Fatal(args)
		}
	}
	for _, selected := range [][]string{{"--project", "--agent", "codex", "--agent", "gemini"}, {"--dir", filepath.Join(base, "custom")}} {
		args := append([]string{"skill", "install"}, selected...)
		if code, _, err := skillCLI(t, args...); code != 0 {
			t.Fatal(args, err)
		}
	}
	for _, sub := range []string{".agents/skills", ".gemini/skills", "custom"} {
		if data, err := os.ReadFile(filepath.Join(base, sub, skillName, "SKILL.md")); err != nil || string(data) != skills.Document {
			t.Fatal(sub, err)
		}
	}
	target := filepath.Join(base, "blocked")
	for _, name := range []string{"WECOM_CHAT_TASK_TOKEN", "WECOM_CHAT_SOCKET", "WECOM_CHAT_CONTEXT"} {
		t.Setenv(name, "synthetic")
		for _, arg := range []string{"--dry-run", "--allow-writes"} {
			code, _, err := skillCLI(t, "skill", "install", "--dir", target, arg)
			if code == 0 || !strings.Contains(err, "OPERATOR_SESSION_REQUIRED") {
				t.Fatal(code, err)
			}
		}
		t.Setenv(name, "")
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("blocked install wrote a file", err)
	}
	if err := os.Symlink(base, target); err != nil {
		t.Fatal(err)
	}
	if code, _, err := skillCLI(t, "skill", "install", "--dir", target); code == 0 || !strings.Contains(err, "UNSAFE_PATH") {
		t.Fatal(code, err)
	}
	if err := os.Mkdir(filepath.Join(base, skillName), 0755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(base, "keep.md")
	if err := os.WriteFile(source, []byte("personal"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, filepath.Join(base, skillName, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"install", "path", "status"} {
		if code, _, err := skillCLI(t, "skill", verb, "--dir", base); code == 0 || !strings.Contains(err, "SKILL_PATH") {
			t.Fatal(code, err)
		}
	}
	if b, err := os.ReadFile(source); err != nil || string(b) != "personal" {
		t.Fatal("symlink target changed", err)
	}
}

func TestSkillRefreshRepairsUnsafeIdenticalCopy(t *testing.T) {
	base := skillHome(t)
	args := []string{"skill", "install", "--dir", base}
	if code, _, diag := skillCLI(t, args...); code != 0 {
		t.Fatal(diag)
	}
	file := filepath.Join(base, skillName, "SKILL.md")
	if err := os.Chmod(file, 0666); err != nil {
		t.Fatal(err)
	}
	if code, _, diag := skillCLI(t, args...); code != 0 {
		t.Fatal(diag)
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0644 {
		t.Fatal("identical writable file was not repaired", err)
	}

	other := filepath.Join(base, "other.md")
	if err := os.Link(file, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(other, 0666); err != nil {
		t.Fatal(err)
	}
	code, out, diag := skillCLI(t, "skill", "status", "--dir", base)
	if code != 0 || !strings.Contains(out, `"status": "unsafe"`) {
		t.Fatal(code, out, diag)
	}
	if code, _, diag := skillCLI(t, args...); code != 0 {
		t.Fatal(diag)
	}
	a, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(other)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(a, b) || a.Mode().Perm() != 0644 || b.Mode().Perm() != 0666 {
		t.Fatal("repair changed neighbor or preserved unsafe inode", a.Mode(), b.Mode())
	}
}

func TestSkillStatusRecoveryPreservesSelection(t *testing.T) {
	base := skillHome(t)
	t.Chdir(base)
	custom := filepath.Join(base, "a b'c")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--dir", custom}, "wecom-chat-cli skill install --dir='" + base + "/a b'\\''c'"},
		{[]string{"--project", "--agent", "codex,cursor"}, "wecom-chat-cli skill install --project --agent codex,cursor"},
		{[]string{"--agent", "codex"}, "wecom-chat-cli skill install --agent codex"},
		{nil, "Choose a host with wecom-chat-cli skill install --agent ID, or use wecom-chat-cli skill install --dir PATH."},
	} {
		code, out, diag := skillCLI(t, append([]string{"skill", "status"}, tc.args...)...)
		var result struct {
			Steps []string `json:"next_steps"`
		}
		if code != 0 || json.Unmarshal([]byte(out), &result) != nil || len(result.Steps) == 0 || result.Steps[0] != tc.want {
			t.Fatal(tc.args, code, out, diag)
		}
	}
}
