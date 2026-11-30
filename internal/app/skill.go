package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/angelmsger/agent-cli-kit/output"
	kit "github.com/angelmsger/agent-cli-kit/skill"
	"github.com/angelmsger/wecom-chat-cli/internal/securefs"
	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
	"github.com/angelmsger/wecom-chat-cli/skills"
	"github.com/spf13/cobra"
)

const skillName = "wecom-chat"
const skillLoadedEnv = "WECOM_CHAT_SKILL_LOADED"

type skillTarget struct {
	Agent string `json:"agent,omitempty"`
	Path  string `json:"path"`
}

type skillResult struct {
	skillTarget
	Status    string `json:"status"`
	Version   string `json:"version,omitempty"`
	Alignment string `json:"alignment,omitempty"`
	DryRun    bool   `json:"dry_run,omitempty"`
}

func skillTargets(ids []string, dir string, project bool) ([]skillTarget, error) {
	if dir != "" {
		if len(ids) > 0 || project {
			return nil, e.New(e.CategoryUsage, "SKILL_FLAGS", "Use --dir alone, or choose agent directories with --agent and --project.")
		}
		base, err := filepath.Abs(dir)
		if err != nil {
			return nil, e.New(e.CategoryConfig, "SKILL_PATH", "Cannot resolve the skills directory.")
		}
		return []skillTarget{{Path: filepath.Join(base, skillName)}}, nil
	}
	var base string
	var err error
	if project {
		base, err = os.Getwd()
	} else {
		base, err = os.UserHomeDir()
	}
	if err != nil {
		return nil, e.New(e.CategoryConfig, "SKILL_PATH", "Cannot locate the agent directories.")
	}
	var agents []kit.Agent
	if len(ids) == 0 {
		agents = kit.Detect(os.DirFS(base), project)
	} else {
		for _, id := range ids {
			a, ok := kit.AgentByID(id)
			if !ok {
				return nil, e.New(e.CategoryUsage, "SKILL_AGENT", "Unknown agent ID.").WithHint("Supported agents: " + strings.Join(kit.AgentIDs(), ", "))
			}
			agents = append(agents, a)
		}
	}
	targets := make([]skillTarget, 0, len(agents))
	for _, a := range agents {
		path := a.Destination(base, skillName, project)
		if project {
			path = filepath.Join(base, path)
		}
		targets = append(targets, skillTarget{Agent: a.ID, Path: path})
	}
	return targets, nil
}

// checkSkillTarget inspects the path even in a preview. The embedded document
// is the only managed file. An adjacent host file or another agent's guide stays in place.
func checkSkillTarget(dir string) (os.FileInfo, error) {
	if err := securefs.CheckExistingAncestor(dir); err != nil {
		return nil, err
	}
	info, err := os.Lstat(filepath.Join(dir, "SKILL.md"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, e.New(e.CategoryConfig, "SKILL_PATH", "The Skill destination must be a regular file or absent.")
	}
	return info, nil
}

func refreshSkill(dir string, existing os.FileInfo, data []byte) error {
	path := filepath.Join(dir, "SKILL.md")
	if existing != nil && existing.Size() == int64(len(data)) && securefs.File(path, false) == nil {
		old, err := os.ReadFile(path)
		if err != nil {
			return e.New(e.CategoryConfig, "SKILL_READ", "Cannot read the installed companion Skill.")
		}
		if bytes.Equal(old, data) {
			return nil
		}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return e.New(e.CategoryConfig, "SKILL_WRITE", "Cannot create the companion Skill directory.")
	}
	if err := securefs.WritePublicAtomic(path, data); err != nil {
		if ce, ok := err.(*e.CLIError); ok {
			return ce
		}
		return e.New(e.CategoryConfig, "SKILL_WRITE", "Cannot install the companion Skill.").WithHint("Check the destination and re-run skill install.")
	}
	return nil
}

// skillInstallStep names the same selected targets as the status request.
func skillInstallStep(ids []string, dir string, project bool, detected bool) string {
	step := "wecom-chat-cli skill install"
	if dir != "" {
		// Quote the operator-provided path as one literal POSIX shell argument.
		return step + " --dir='" + strings.ReplaceAll(dir, "'", "'\\''") + "'"
	}
	if project {
		step += " --project"
	}
	if len(ids) != 0 {
		return step + " --agent " + strings.Join(ids, ",")
	}
	if !detected {
		return "Choose a host with " + step + " --agent ID, or use wecom-chat-cli skill install --dir PATH."
	}
	return step
}

// Worker commands can report a stale loaded guide without inspecting host files.
func skillDriftNotice(c *cobra.Command) {
	reported := os.Getenv(skillLoadedEnv)
	if reported == "" || os.Getenv("WECOM_CHAT_NO_SKILL_HINT") == "1" {
		return
	}
	version := kit.Version([]byte(skills.Document))
	loaded := kit.Loaded(reported, version)
	if loaded.Status != "current" {
		output.EmitNotice(c.ErrOrStderr(), map[string]any{"_notice": map[string]any{
			"skill":      map[string]string{"status": loaded.Status, "loaded_version": loaded.Version, "embedded_version": version},
			"next_steps": []string{"Have the trusted host run wecom-chat-cli skill install and reload the worker context."},
		}})
	}
}

func skillCommands(dryRun *bool, emit func(*cobra.Command, any) error) *cobra.Command {
	group := &cobra.Command{Use: "skill", Short: "Install and inspect the bundled companion Skill"}
	data := []byte(skills.Document)
	version := kit.Version(data)
	group.AddCommand(&cobra.Command{Use: "show", Short: "Print the embedded companion Skill", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		_, err := io.WriteString(c.OutOrStdout(), skills.Document)
		return err
	}})
	for _, spec := range []struct{ verb, short string }{
		{"install", "Install or refresh wecom-chat/SKILL.md in the selected agent directories"},
		{"path", "List selected Skill destinations and installation state"},
		{"status", "Compare loaded, installed and embedded Skill versions"},
	} {
		verb := spec.verb
		var ids []string
		var dir string
		var project bool
		c := &cobra.Command{Use: verb, Short: spec.short, Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
			if err := requireOperatorSession(c); err != nil {
				return err
			}
			targets, err := skillTargets(ids, dir, project)
			if err != nil {
				return err
			}
			if verb == "install" && len(targets) == 0 {
				return e.New(e.CategoryUsage, "SKILL_NO_AGENT", "No coding agent detected.").WithHint("Select --agent or --dir to choose a Skill destination.")
			}
			rows := make([]skillResult, 0, len(targets))
			for _, target := range targets {
				info, err := checkSkillTarget(target.Path)
				if err != nil {
					return err
				}
				if verb == "install" && !*dryRun {
					if err := refreshSkill(target.Path, info, data); err != nil {
						return err
					}
				}
				file := filepath.Join(target.Path, "SKILL.md")
				v := kit.Installation{Status: "not_installed"}
				switch {
				case verb == "install" && !*dryRun:
					v = kit.Installation{Status: "installed", Version: version, Alignment: "current"}
				case info != nil:
					if err := securefs.File(file, false); err != nil {
						// An actual install can safely replace an untrusted regular inode.
						// Avoid reading its contents for status or preview.
						v = kit.Installation{Status: "unsafe", Alignment: "unknown"}
					} else {
						v = kit.Inspect(os.DirFS(target.Path), "SKILL.md", version)
						if v.Status != "installed" {
							return e.New(e.CategoryConfig, "SKILL_READ", "Cannot inspect the installed companion Skill.")
						}
					}
				}
				row := skillResult{skillTarget: target, Status: v.Status, Version: v.Version, Alignment: v.Alignment}
				if verb == "install" && *dryRun {
					row.Status, row.Version, row.DryRun = "planned", version, true
				}
				rows = append(rows, row)
			}
			if verb != "status" {
				return emit(c, rows)
			}
			loaded := kit.Loaded(os.Getenv(skillLoadedEnv), version)
			needInstall := len(rows) == 0
			for _, row := range rows {
				needInstall = needInstall || row.Alignment != "current"
			}
			steps := []string{}
			if needInstall {
				steps = append(steps, skillInstallStep(ids, dir, project, len(rows) != 0))
			}
			if loaded.Status != "current" {
				steps = append(steps, "Reload the agent context to load the matching Skill.")
			}
			return emit(c, map[string]any{"loaded": loaded.Loaded, "loaded_env": skillLoadedEnv, "loaded_version": loaded.Version, "loaded_status": loaded.Status, "embedded_version": version, "installs": rows, "next_steps": steps})
		}}
		c.Flags().StringSliceVar(&ids, "agent", nil, "Target agent IDs from agent-cli-kit (for example codex or claude-code); defaults to detected hosts")
		c.Flags().StringVar(&dir, "dir", "", "Use this explicit parent skills directory")
		c.Flags().BoolVar(&project, "project", false, "Use project-local agent directories")
		group.AddCommand(c)
	}
	return group
}
