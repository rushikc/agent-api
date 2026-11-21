package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/hotkey"
	"github.com/spf13/cobra"
)

func newHotkeyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hotkey",
		Short: "Double-tap Right Command helper (does not auto-install)",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "install",
		Short: "Build if needed and install the launchd agent (explicit)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			helper, err := hotkey.FindHelper()
			if err != nil {
				return err
			}
			tmuxPath, err := hotkey.ResolveTmux()
			if err != nil {
				return err
			}
			res, err := hotkey.Install(helper, cfg.HotkeyLogPath())
			if err != nil {
				return err
			}
			if !res.Restarted {
				fmt.Println("hotkey helper up to date")
				return nil
			}
			fmt.Println("wrote", res.Plist)
			fmt.Println("tmux:", tmuxPath)
			fmt.Println("restarted", hotkey.LaunchdLabel)
			fmt.Println("if the helper exits, enable System Settings → Privacy & Security → Accessibility (and Input Monitoring) for", helper)
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "uninstall",
		Short: "Remove the launchd agent",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := hotkey.Uninstall(); err != nil {
				return err
			}
			fmt.Println("removed", hotkey.LaunchdLabel)
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show running, trusted, and last trigger",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			helper, herr := hotkey.FindHelper()
			fmt.Println("helper:", orErr(helper, herr))
			if herr == nil {
				fmt.Println(hotkey.FormatHelperSignature(helper))
			}
			running := hotkey.Running()
			fmt.Println("running:", running)
			label := hotkey.TrustLabel(cfg.HotkeyStatePath())
			fmt.Println("trusted:", label)
			if herr == nil {
				ok, err := hotkey.HelperCheckTrust(helper)
				if err != nil {
					fmt.Println("check-trust:", err)
				} else {
					fmt.Println("check-trust:", ok)
				}
				if hint := hotkey.TrustHint(running, label, ok, err); hint != "" {
					fmt.Println(hint)
				}
			} else if hint := hotkey.TrustHint(running, label, false, herr); hint != "" {
				fmt.Println(hint)
			}
			fmt.Println(hotkey.FormatClientLookup())
			fmt.Println("last_trigger:", lastTrigger(cfg))
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "test",
		Short: "Run the helper in the foreground and print taps",
		RunE: func(cmd *cobra.Command, args []string) error {
			helper, err := hotkey.FindHelper()
			if err != nil {
				return err
			}
			c := exec.Command(helper, "--test")
			c.Stdin = os.Stdin
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			return c.Run()
		},
	})
	return cmd
}

func orErr(v string, err error) string {
	if err != nil {
		return err.Error()
	}
	return v
}

func lastTrigger(cfg *config.Config) string {
	b, err := os.ReadFile(cfg.HotkeyStatePath())
	if err != nil {
		return "never"
	}
	var st struct {
		LastTrigger int64 `json:"last_trigger"`
	}
	if json.Unmarshal(b, &st) != nil || st.LastTrigger == 0 {
		return "never"
	}
	return time.Unix(st.LastTrigger, 0).Local().Format(time.RFC3339)
}
