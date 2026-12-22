package platform

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeCommandRunner struct {
	name string
	args []string
	output []byte
	err error
}

func (f *fakeCommandRunner) CombinedOutput(_ context.Context, name string, args ...string) ([]byte, error) {
	f.name = name
	f.args = append([]string(nil), args...)
	return f.output, f.err
}

func TestReadServiceLogsUsesCurrentAndLegacyUnits(t *testing.T) {
	runner := &fakeCommandRunner{output: []byte("journal output")}
	got, err := ReadServiceLogs(context.Background(), runner)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "journal output" {
		t.Fatalf("output=%q", got)
	}
	if runner.name != "journalctl" {
		t.Fatalf("command=%q", runner.name)
	}
	want := []string{"-u", "s5m-server", "-u", "s5m-next", "-n", "100", "--no-pager", "-o", "short-iso", "--quiet"}
	if !reflect.DeepEqual(runner.args, want) {
		t.Fatalf("args=%v want %v", runner.args, want)
	}
}

func TestReadServiceLogsReturnsCommandErrorAndOutput(t *testing.T) {
	wantErr := errors.New("permission denied")
	runner := &fakeCommandRunner{output: []byte("journal denied"), err: wantErr}
	got, err := ReadServiceLogs(context.Background(), runner)
	if !errors.Is(err, wantErr) || string(got) != "journal denied" {
		t.Fatalf("output=%q err=%v", got, err)
	}
}

func TestNormalizeServiceLogOutput(t *testing.T) {
	input := []byte("2026-12-22T12:00:00Z host.bytevirt.com systemd[1]: s5m-next.service: time=2026-12-22T12:00:01Z ready\n\n")
	got := NormalizeServiceLogOutput(input)
	if got != "2026-12-22 12:00:00 S5M: ready" {
		t.Fatalf("normalized output=%q", got)
	}
}
