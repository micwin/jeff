// tui.go opens Jeff's persistent native Codex session through lactl and keeps
// the prompt semaphore, Vaultline preparation and console farewell lifecycle.
package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"jeff/internal/agent"
)

func newChatCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chat",
		Short: "Start the interactive Jeff chat",
		Long: `Open the existing Jeff session with "lactl open jeff".

The lactl alias must match the session configured by "jeff codex init".
Jeff requires unmanaged native Codex; launcher policy controls permissions,
working directory, model and browser access. No session is created or rebound.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := commandContextFrom(cmd)
			if err != nil {
				return err
			}
			return runTUI(cmd.Context(), ctx)
		},
	}
	return cmd
}

func runTUI(runCtx context.Context, ctx *commandContext) error {
	cfg, err := ctx.loadConfig()
	if err != nil {
		return err
	}

	sessionID := configuredCodexSession(cfg)
	if sessionID == "" {
		return errors.New("no active Jeff session - run 'jeff codex init' first")
	}

	if err := ensureChatVaultlineStore(runCtx, ctx); err != nil {
		return err
	}

	resumeArgs, markInjected, err := chatResumeArgs(ctx, sessionID)
	if err != nil {
		return err
	}
	cmd, err := jeffSessionCommand(runCtx, sessionID, resumeArgs...)
	if err != nil {
		return err
	}
	cmd.Stdout = ctx.stdout
	cmd.Stderr = ctx.stderr
	cmd.Stdin = ctx.stdin

	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if exitErr.ExitCode() < 0 {
				fmt.Fprintln(ctx.stdout, "Unterirdisch!")
			} else {
				fmt.Fprintln(ctx.stdout, "Aaaaaaahhhh")
			}
		} else {
			fmt.Fprintln(ctx.stdout, "Unterirdisch!")
		}
		return fmt.Errorf("jeff chat failed: %w", err)
	}
	fmt.Fprintln(ctx.stdout, "jeff sagt tschüß")
	if markInjected {
		if err := agent.MarkPromptInjected(ctx.store, sessionID); err != nil {
			return err
		}
	}

	cfg.RecordSession(strings.TrimSpace(sessionID))
	if err := ctx.saveConfig(cfg); err != nil {
		return err
	}

	return nil
}

func chatResumeArgs(ctx *commandContext, sessionID string) ([]string, bool, error) {
	injected, err := agent.PromptInjected(ctx.store, sessionID)
	if err != nil {
		return nil, false, err
	}
	if injected {
		return nil, false, nil
	}
	prompt, err := agent.SystemPrompt(ctx.store)
	if err != nil {
		return nil, false, err
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, false, nil
	}
	return []string{prompt}, true, nil
}
