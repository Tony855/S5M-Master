package app

import (
	"errors"

	"s5m-server/internal/domain"
)

var ErrAgentCommandPending = errors.New("pending command already exists")

type Store struct{ db *postgresDB }

type User = domain.User
type Instance = domain.Instance
type Proxy = domain.Proxy
type AgentApplySnapshot = domain.AgentApplySnapshot
