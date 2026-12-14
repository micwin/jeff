// vl_executor.go runs the installed Vaultline CLI without embedding a copy in Jeff.
// Daemon and store lifecycle are handled by vl_runtime.go.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

type vaultlineRunner struct {
	path string
}

type vaultlineStdio struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

func vaultlineRunnerFor() (*vaultlineRunner, error) {
	path, err := exec.LookPath("vaultline")
	if err != nil {
		return nil, fmt.Errorf("vaultline binary not found in PATH; install Vaultline separately: %w", err)
	}
	return &vaultlineRunner{path: path}, nil
}

func (r *vaultlineRunner) Run(ctx context.Context, args []string, stdio vaultlineStdio) error {
	cmd := exec.CommandContext(ctx, r.path, args...)
	cmd.Stdin = stdio.Stdin
	cmd.Stdout = stdio.Stdout
	cmd.Stderr = stdio.Stderr
	return cmd.Run()
}

func (r *vaultlineRunner) Output(ctx context.Context, args []string) ([]byte, error) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, r.path, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			return stdout.Bytes(), fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}
