package agent

import (
	"context"
	"errors"
	"testing"

	"s5m-server/internal/domain"
)

type applySnapshotRepositoryStub struct {
	revision int64
	sourceRoutingRevision int64
	snapshot *domain.AgentApplySnapshot
	revisionErr error
	prepareErr error
	calls []string
	gotMachine, gotRequest, gotYAML, gotDraft string
	gotRevision int64
	gotSourceRoutingRevision int64
}

func (s *applySnapshotRepositoryStub) AgentAuthorizationRevision(_ context.Context, machine string) (int64, error) {
	s.calls = append(s.calls, "revision")
	s.gotMachine = machine
	return s.revision, s.revisionErr
}

func (s *applySnapshotRepositoryStub) AgentSourceRoutingRevision(_ context.Context, machine string) (int64, error) {
	s.calls = append(s.calls, "source_revision")
	s.gotMachine = machine
	return s.sourceRoutingRevision, nil
}

func (s *applySnapshotRepositoryStub) PrepareAgentApplySnapshotWithRoutingFence(
	_ context.Context, machine, request, yaml string, revision, sourceRevision int64, draft string,
) (*domain.AgentApplySnapshot, error) {
	s.calls = append(s.calls, "prepare")
	s.gotMachine, s.gotRequest, s.gotYAML, s.gotDraft = machine, request, yaml, draft
	s.gotRevision, s.gotSourceRoutingRevision = revision, sourceRevision
	return s.snapshot, s.prepareErr
}

func TestApplyServiceCreatesFencedSnapshotInOrder(t *testing.T) {
	want := &domain.AgentApplySnapshot{Generation: 7, RequestID: "apply-7", SHA256: "policy-hash", State: "pending"}
	repo := &applySnapshotRepositoryStub{revision: 12, sourceRoutingRevision: 27, snapshot: want}
	service := NewApplyService(repo)
	buildCalled := false
	buildCtx := context.WithValue(context.Background(), struct{}{}, "apply-builder-context")
	got, err := service.CreateApprovedSnapshot(buildCtx, "agent-1", "apply-7",
		func(gotCtx context.Context, machine string) (string, string, error) {
			buildCalled = true
			if gotCtx != buildCtx { t.Fatal("candidate builder did not receive the Apply request context") }
			if machine != "agent-1" { t.Fatalf("builder received machine %q", machine) }
			return "mixed-port: 7890\n", "draft-sha256", nil
		})
	if err != nil { t.Fatal(err) }
	if got != want || !buildCalled { t.Fatalf("unexpected result: got=%+v buildCalled=%v", got, buildCalled) }
	if len(repo.calls) != 3 || repo.calls[0] != "revision" || repo.calls[1] != "source_revision" || repo.calls[2] != "prepare" {
		t.Fatalf("repository operation order = %v", repo.calls)
	}
	if repo.gotMachine != "agent-1" || repo.gotRequest != "apply-7" ||
		repo.gotYAML != "mixed-port: 7890\n" || repo.gotDraft != "draft-sha256" || repo.gotRevision != 12 || repo.gotSourceRoutingRevision != 27 {
		t.Fatalf("fence arguments were not preserved: %+v", repo)
	}
}

func TestApplyServiceDoesNotBuildWhenRevisionReadFails(t *testing.T) {
	repo := &applySnapshotRepositoryStub{revisionErr: errors.New("database unavailable")}
	called := false
	_, err := NewApplyService(repo).CreateApprovedSnapshot(context.Background(), "agent-1", "r1",
		func(context.Context, string) (string, string, error) { called = true; return "yaml", "digest", nil })
	if err == nil || called { t.Fatalf("revision failure must stop candidate build: err=%v called=%v", err, called) }
	if len(repo.calls) != 1 { t.Fatalf("unexpected repository calls: %v", repo.calls) }
}

func TestApplyServiceDoesNotPersistWhenCandidateBuildFails(t *testing.T) {
	repo := &applySnapshotRepositoryStub{revision: 3}
	_, err := NewApplyService(repo).CreateApprovedSnapshot(context.Background(), "agent-1", "r1",
		func(context.Context, string) (string, string, error) { return "", "", errors.New("policy review required") })
	if err == nil { t.Fatal("candidate build error was discarded") }
	if len(repo.calls) != 2 || repo.calls[0] != "revision" || repo.calls[1] != "source_revision" {
		t.Fatalf("failed candidate must not allocate snapshot: %v", repo.calls)
	}
}

func TestApplyServiceRejectsIncompleteCandidateAndEmptyRepositoryResult(t *testing.T) {
	for _, tc := range []struct{name, yaml, digest string; snapshot *domain.AgentApplySnapshot}{
		{name: "empty yaml", yaml: "", digest: "draft", snapshot: &domain.AgentApplySnapshot{}},
		{name: "empty digest", yaml: "yaml", digest: "", snapshot: &domain.AgentApplySnapshot{}},
		{name: "empty snapshot", yaml: "yaml", digest: "draft", snapshot: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &applySnapshotRepositoryStub{revision: 1, snapshot: tc.snapshot}
			_, err := NewApplyService(repo).CreateApprovedSnapshot(context.Background(), "agent-1", "r1",
				func(context.Context, string) (string, string, error) { return tc.yaml, tc.digest, nil })
			if err == nil { t.Fatal("incomplete Apply result accepted") }
		})
	}
}

func TestApplyServiceRejectsMissingDependencies(t *testing.T) {
	if _, err := NewApplyService(nil).CreateApprovedSnapshot(context.Background(), "a", "r", func(context.Context, string)(string,string,error){return "y","d",nil}); err == nil {
		t.Fatal("missing repository accepted")
	}
	if _, err := NewApplyService(&applySnapshotRepositoryStub{}).CreateApprovedSnapshot(context.Background(), "a", "r", nil); err == nil {
		t.Fatal("missing candidate builder accepted")
	}
}
