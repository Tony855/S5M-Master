package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAtomicWriteFileCrashAtDurabilityBoundaries(t *testing.T) {
	if step := os.Getenv("S5M_ATOMIC_CRASH_STEP"); step != "" {
		path := os.Getenv("S5M_ATOMIC_CRASH_PATH")
		err := atomicWriteFileWithCrashHook(path, []byte("new-complete-state"), 0600, func(boundary string) {
			if boundary == step {
				os.Exit(86)
			}
		})
		if err != nil {
			t.Fatalf("atomic write before injected crash: %v", err)
		}
		t.Fatalf("crash boundary %q was not reached", step)
	}

	// The child is terminated without running deferred cleanup. Before rename,
	// readers must still see the old complete file; after rename, they must see
	// the new complete file. In no case may the destination be partial.
	tests := []struct {
		name string
		want string
	}{
		{name: "temp-write", want: "old-complete-state"},
		{name: "file-fsync", want: "old-complete-state"},
		{name: "file-close", want: "old-complete-state"},
		{name: "rename", want: "new-complete-state"},
		{name: "directory-fsync", want: "new-complete-state"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "authorization-revocation-v2.state")
			if err := os.WriteFile(path, []byte("old-complete-state"), 0600); err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command(os.Args[0], "-test.run=^TestAtomicWriteFileCrashAtDurabilityBoundaries$")
			cmd.Env = append(os.Environ(),
				"S5M_ATOMIC_CRASH_STEP="+tc.name,
				"S5M_ATOMIC_CRASH_PATH="+path,
			)
			err := cmd.Run()
			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 86 {
				t.Fatalf("child did not terminate at %s boundary: err=%v", tc.name, err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("destination missing after %s crash: %v", tc.name, err)
			}
			if string(got) != tc.want {
				t.Fatalf("destination after %s crash = %q, want complete state %q", tc.name, got, tc.want)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0600 {
				t.Fatalf("destination mode after %s crash = %o, want 0600", tc.name, info.Mode().Perm())
			}
		})
	}
}
