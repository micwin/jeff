// session_launcher.go routes specialist launches through lactl and checks that
// Jeff's interactive entrypoint still selects its existing native Codex session.
package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

const sessionLauncherExecutable = "lactl"

func sessionLauncherCommand(args ...string) *exec.Cmd {
	return exec.Command(sessionLauncherExecutable, args...)
}

func launcherField(output, name string) string {
	for _, line := range strings.Split(output, "\n") {
		if value, ok := strings.CutPrefix(line, name+": "); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func jeffSessionCommand(runCtx context.Context, sessionID string, prompt ...string) (*exec.Cmd, error) {
	// An alias must never silently resume another identity than Jeff configured.
	policy, err := exec.CommandContext(runCtx, sessionLauncherExecutable, "show-policy", "jeff").Output()
	if err != nil {
		return nil, fmt.Errorf("inspect lactl Jeff policy: %w", err)
	}
	key := launcherField(string(policy), "session_key")
	if key == "" {
		return nil, fmt.Errorf("lactl Jeff policy has no session_key")
	}
	boundID, err := exec.CommandContext(runCtx, "vaultline", "secret", "get", key).Output()
	if err != nil {
		return nil, fmt.Errorf("resolve lactl Jeff session binding: %w", err)
	}
	if strings.TrimSpace(string(boundID)) != strings.TrimSpace(sessionID) {
		return nil, fmt.Errorf("Jeff and lactl session bindings differ; reconcile them explicitly without replacing either identity")
	}

	// This launcher cutover deliberately keeps native Codex storage and hooks.
	harness, err := exec.CommandContext(runCtx, sessionLauncherExecutable, "harness", "show", "jeff").Output()
	if err != nil {
		return nil, fmt.Errorf("inspect lactl Jeff harness: %w", err)
	}
	if launcherField(string(harness), "Harness") != "codex" || launcherField(string(harness), "Managed") != "false" {
		return nil, fmt.Errorf("Jeff requires an unmanaged native Codex session; harness adoption is not enabled")
	}
	return exec.CommandContext(runCtx, sessionLauncherExecutable, append([]string{"open", "jeff"}, prompt...)...), nil
}
