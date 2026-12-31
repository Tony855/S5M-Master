package agent

import (
	"context"
	"fmt"

	"s5m-server/internal/domain"
)

// ApplySnapshotRepository is the durable boundary for administrator-approved
// Agent Apply snapshots. Implementations must fence the snapshot against the
// authorization revision, source-routing revision, and exact reviewed draft digest.
type ApplySnapshotRepository interface {
	AgentAuthorizationRevision(ctx context.Context, machineCode string) (int64, error)
	AgentSourceRoutingRevision(ctx context.Context, machineCode string) (int64, error)
	PrepareAgentApplySnapshotWithRoutingFence(
		ctx context.Context,
		machineCode, requestID, policyYAML string,
		expectedAuthorizationRevision, expectedSourceRoutingRevision int64,
		expectedDraftSHA256 string,
	) (*domain.AgentApplySnapshot, error)
}

// ApplyCandidateBuilder builds the exact per-Agent runtime candidate and
// returns the digest of the administrator-saved draft from which it was built.
// It must not persist a snapshot or mutate the saved draft.
type ApplyCandidateBuilder func(ctx context.Context, machineCode string) (policyYAML, draftSHA256 string, err error)

// ApplyService coordinates the explicit Apply use case. It deliberately does
// not expose snapshot creation through ordinary config.request handling.
type ApplyService struct {
	repository ApplySnapshotRepository
}

func NewApplyService(repository ApplySnapshotRepository) *ApplyService {
	return &ApplyService{repository: repository}
}

// CreateApprovedSnapshot is the sole use-case entry point for allocating an
// immutable Apply generation. The repository rechecks all captured policy
// revisions inside its serializable transaction to close candidate-build races.
func (s *ApplyService) CreateApprovedSnapshot(
	ctx context.Context,
	machineCode, requestID string,
	build ApplyCandidateBuilder,
) (*domain.AgentApplySnapshot, error) {
	if s == nil || s.repository == nil {
		return nil, fmt.Errorf("Agent Apply repository is not configured")
	}
	if build == nil {
		return nil, fmt.Errorf("Agent Apply candidate builder is not configured")
	}
	revision, err := s.repository.AgentAuthorizationRevision(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("read Agent authorization revision: %w", err)
	}
	sourceRoutingRevision, err := s.repository.AgentSourceRoutingRevision(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("read Agent source routing revision: %w", err)
	}
	policyYAML, draftSHA256, err := build(ctx, machineCode)
	if err != nil {
		return nil, err
	}
	if policyYAML == "" || draftSHA256 == "" {
		return nil, fmt.Errorf("Agent Apply candidate and reviewed draft digest must not be empty")
	}
	snapshot, err := s.repository.PrepareAgentApplySnapshotWithRoutingFence(
		ctx, machineCode, requestID, policyYAML, revision, sourceRoutingRevision, draftSHA256,
	)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, fmt.Errorf("Agent Apply repository returned an empty snapshot")
	}
	return snapshot, nil
}
