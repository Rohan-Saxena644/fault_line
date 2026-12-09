package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"faultline/internal/evidence"
)

type Connection struct {
	Destination string
	Port        int
	Agent       string
}

func (c Connection) command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	if !safeWord(c.Destination, "._-:@") || strings.HasPrefix(c.Destination, "-") {
		return nil, errors.New("expected an SSH host alias or user@host")
	}
	if !strings.HasPrefix(c.Agent, "/") || path.Clean(c.Agent) != c.Agent || !safeWord(c.Agent, "._-/") {
		return nil, errors.New("agent must be an absolute guest path")
	}
	if c.Port < 0 || c.Port > 65535 {
		return nil, errors.New("invalid SSH port")
	}
	ssh := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=2", "-o", "ServerAliveCountMax=2"}
	if c.Port != 0 {
		ssh = append(ssh, "-p", strconv.Itoa(c.Port))
	}
	ssh = append(ssh, "--", c.Destination, "exec "+c.Agent+" "+strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, "ssh", ssh...)
	cmd.WaitDelay = time.Second
	return cmd, nil
}

func safeWord(s, punctuation string) bool {
	if s == "" || len(s) > 240 {
		return false
	}
	for _, ch := range s {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || strings.ContainsRune(punctuation, ch)) {
			return false
		}
	}
	return true
}

type cappedLog struct {
	data      bytes.Buffer
	truncated bool
}

func (l *cappedLog) Write(p []byte) (int, error) {
	const limit = 8192
	n := min(len(p), limit-l.data.Len())
	l.truncated = l.truncated || n < len(p)
	l.data.Write(p[:n])
	return len(p), nil
}

func (c Connection) Check(ctx context.Context) (evidence.Target, error) {
	var target evidence.Target
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd, err := c.command(ctx, "identify")
	if err != nil {
		return target, err
	}
	var stdout, stderr cappedLog
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return target, fmt.Errorf("identify target: %w (%s)", err, strings.TrimSpace(stderr.data.String()))
	}
	if stdout.truncated {
		return target, errors.New("oversize target identity")
	}
	if err := json.Unmarshal(stdout.data.Bytes(), &target); err != nil {
		return target, fmt.Errorf("invalid target identity: %w", err)
	}
	if target.OS != "QNX" || (target.Release != "8.0" && !strings.HasPrefix(target.Release, "8.0.")) || target.Arch != "x86_64" {
		return target, errors.New("expected a QNX 8.0 x86_64 target")
	}
	return target, nil
}
