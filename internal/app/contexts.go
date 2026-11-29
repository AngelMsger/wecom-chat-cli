package app

import (
	"os"
	"path/filepath"

	kit "github.com/angelmsger/agent-cli-kit/config"
	"github.com/angelmsger/agent-cli-kit/output"
	"github.com/angelmsger/wecom-chat-cli/internal/config"
	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
	"github.com/spf13/cobra"
)

func resolveBrokerScope(cmd *cobra.Command, configDir, useContext, socket, botID, deployment string, required bool) (string, string, string, error) {
	// Fast path preserving v0.4.0 direct flag invocations without reading config.yaml.
	if useContext == "" && os.Getenv("WECOM_CHAT_CONTEXT") == "" && socket != "" && botID != "" && deployment != "" {
		return socket, botID, deployment, nil
	}
	dir, err := config.ClientDir(configDir)
	if err != nil {
		if !required && socket == "" && botID == "" && deployment == "" && useContext == "" && os.Getenv("WECOM_CHAT_CONTEXT") == "" && os.Getenv("WECOM_CHAT_SOCKET") == "" && os.Getenv("WECOM_CHAT_BOT_ID") == "" && os.Getenv("WECOM_CHAT_DEPLOYMENT") == "" {
			return "", "", "", nil
		}
		if socket != "" || botID != "" || deployment != "" {
			return socket, botID, deployment, nil
		}
		return "", "", "", e.New(e.CategoryConfig, "CONFIG_PATH", "Cannot locate client configuration; supply --config-dir or explicit --socket, --bot-id, and --deployment.")
	}
	flags := kit.Values{}
	if socket != "" {
		flags["socket"] = socket
	}
	if botID != "" {
		flags["bot_id"] = botID
	}
	if deployment != "" {
		flags["deployment"] = deployment
	}
	f, res, err := config.ResolveClient(dir, useContext, flags, false)
	if err != nil {
		return "", "", "", err
	}
	if res.ActiveContext == "" {
		if len(f.Contexts) > 1 && required && (res.Values["socket"] == "" || res.Values["bot_id"] == "" || res.Values["deployment"] == "") {
			return "", "", "", e.New(e.CategoryConfig, "CONTEXT_REQUIRED", "Select a broker context with --use-context or pass explicit --socket, --bot-id, and --deployment.")
		}
		sock, bot, dep := res.Values["socket"], res.Values["bot_id"], res.Values["deployment"]
		if !required && sock == "" && bot == "" && dep == "" {
			return "", "", "", nil
		}
		return sock, bot, dep, nil
	}
	if err = kit.ValidateService(res.Values); err != nil {
		return "", "", "", err
	}
	if len(res.ContextNames) > 1 && res.ContextSource != kit.ContextSourceFlag && res.ContextSource != kit.ContextSourceEnv && os.Getenv("WECOM_CHAT_NO_CONTEXT_HINT") != "1" {
		output.EmitNotice(cmd.ErrOrStderr(), kit.ContextNotice(res.ActiveContext, res.ContextSource, res.ContextNames))
	}
	return res.Values["socket"], res.Values["bot_id"], res.Values["deployment"], nil
}

func addContextCommands(group *cobra.Command, configDir, format *string, dryRun *bool, emit func(*cobra.Command, any) error) {
	group.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Show the local client context configuration path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := config.ClientDir(*configDir)
			if err != nil {
				return err
			}
			return emit(cmd, map[string]string{"path": filepath.Join(dir, "config.yaml")})
		},
	})
	group.AddCommand(&cobra.Command{
		Use:     "get-contexts",
		Aliases: []string{"contexts"},
		Short:   "List named Chat client contexts",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := config.ClientDir(*configDir)
			if err != nil {
				return err
			}
			f, err := config.ReadClients(dir)
			if err != nil {
				return err
			}
			rows := []map[string]any{}
			for _, c := range f.Contexts {
				rows = append(rows, map[string]any{
					"name":       c.Name,
					"socket":     c.Socket,
					"bot_id":     c.BotID,
					"deployment": c.Deployment,
					"current":    c.Name == f.Current,
				})
			}
			return output.EmitList(rows, "", false, output.Options{Format: *format, Writer: cmd.OutOrStdout(), NoticeWriter: cmd.ErrOrStderr()})
		},
	})

	var setSocket, setBot, setDeployment string
	var overwrite, activate bool
	set := &cobra.Command{
		Use:   "set-context NAME",
		Short: "Save an offline named client context without credentials or broker policy changes",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := kit.NormalizeContextName(args[0])
			if !config.ValidContextName(name) {
				return e.New(e.CategoryUsage, "BAD_CONTEXT_NAME", "Use a lowercase context name with letters, digits, underscores or hyphens.")
			}
			dir, err := config.ClientDir(*configDir)
			if err != nil {
				return err
			}
			flags := kit.Values{}
			for k, v := range map[string]string{"socket": setSocket, "bot_id": setBot, "deployment": setDeployment} {
				if v != "" {
					flags[k] = v
				}
			}
			f, res, err := config.ResolveClient(dir, name, flags, true)
			if err != nil {
				return err
			}
			plan, err := kit.PlanServiceContext(f.Kit(), name, res.Values, res.Sources, overwrite, activate)
			if err != nil {
				return err
			}
			if !*dryRun && plan.Changed {
				if err = config.SaveClients(dir, config.FromKit(plan.File)); err != nil {
					return err
				}
			}
			return emit(cmd, map[string]any{"dry_run": *dryRun, "plan": plan})
		},
	}
	set.Flags().StringVar(&setSocket, "socket", "", "Canonical worker or operator Unix socket path (<=100 bytes)")
	set.Flags().StringVar(&setBot, "bot-id", "", "Expected broker bot ID")
	set.Flags().StringVar(&setDeployment, "deployment", "", "Expected broker deployment name")
	set.Flags().BoolVar(&overwrite, "overwrite", false, "Replace conflicting saved context coordinates")
	set.Flags().BoolVar(&activate, "activate", false, "Make this context current")
	group.AddCommand(set)

	for _, verb := range []string{"use-context", "delete-context"} {
		verb := verb
		var yes bool
		c := &cobra.Command{
			Use:   verb + " NAME",
			Short: verb + " in the local client context file",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				dir, err := config.ClientDir(*configDir)
				if err != nil {
					return err
				}
				f, err := config.ReadClients(dir)
				if err != nil {
					return err
				}
				k := f.Kit()
				if verb == "use-context" {
					_, err = kit.UseContext(&k, args[0])
				} else {
					_, err = kit.DeleteContext(&k, args[0])
				}
				if err != nil {
					return err
				}
				if !*dryRun {
					if verb == "delete-context" && !yes {
						return e.New(e.CategoryUsage, "CONFIRMATION_REQUIRED", "Deleting a saved context requires --yes; this never deletes broker state.")
					}
					if err = config.SaveClients(dir, config.FromKit(k)); err != nil {
						return err
					}
				}
				return emit(cmd, map[string]any{"dry_run": *dryRun, "context": args[0], "current_context": k.CurrentContext, "operation": verb})
			},
		}
		if verb == "delete-context" {
			c.Flags().BoolVar(&yes, "yes", false, "Confirm deleting this saved context entry only")
		}
		group.AddCommand(c)
	}
}
