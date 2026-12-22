package platform

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
)

type CommandRunner interface {
	CombinedOutput(ctx context.Context, name string, args ...string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) CombinedOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func ReadServiceLogs(ctx context.Context, runner CommandRunner) ([]byte, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	return runner.CombinedOutput(ctx, "journalctl",
		"-u", "s5m-server",
		"-u", "s5m-next",
		"-n", "100",
		"--no-pager",
		"-o", "short-iso",
		"--quiet",
	)
}

var (
	byteVirtHostPattern = regexp.MustCompile(`\s+[a-zA-Z0-9.-]+\.bytevirt\.com\s+`)
	timeFieldPattern = regexp.MustCompile(`time=\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z?\s*`)
)

func NormalizeServiceLogOutput(output []byte) string {
	lines := strings.Split(string(output), "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		line = byteVirtHostPattern.ReplaceAllString(line, " ")
		line = strings.ReplaceAll(line, " systemd[1]: ", " ")
		line = strings.ReplaceAll(line, "s5m-next.service:", "S5M:")
		line = timeFieldPattern.ReplaceAllString(line, "")
		if len(line) >= 25 && line[10] == 'T' {
			line = strings.Replace(line[:19], "T", " ", 1) + " " + strings.TrimSpace(line[25:])
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}
