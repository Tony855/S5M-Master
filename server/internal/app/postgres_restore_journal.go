package app

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const postgresRestoreJournalVersion = 1
const postgresRestoreJournalFile = "postgres-restore-journal.json"
const maxPostgresRestoreJournalSize = 64 << 10

var postgresRestoreDatabaseNamePattern = regexp.MustCompile("^[A-Za-z0-9_]{1,63}$")

// Restore staging names append the longest suffix, "_before_restore_" plus
// 16 hexadecimal characters, to the configured target database name. Validate
// the derived identifiers before creating any database or writing a journal.
func validatePostgresRestoreTargetName(target string) error {
	if !postgresRestoreDatabaseNamePattern.MatchString(target) {
		return errors.New("PostgreSQL restore target database name is not a safe identifier")
	}
	const retainedSuffixLength = len("_before_restore_") + 16
	if len(target)+retainedSuffixLength > 63 {
		return fmt.Errorf("PostgreSQL restore target database name is too long: auxiliary name would exceed 63 bytes")
	}
	return nil
}

type postgresRestoreJournal struct {
	Version           int       `json:"version"`
	TargetDatabase    string    `json:"target_database"`
	AppUsername       string    `json:"app_username"`
	CandidateDatabase string    `json:"candidate_database"`
	RetainedDatabase  string    `json:"retained_database"`
	Stage             string    `json:"stage"`
	UpdatedAt         time.Time `json:"updated_at"`
}

var postgresRestoreJournalStages = map[string]struct{}{
	"prepared": {},
	"original_connections_disabled": {},
	"original_renamed": {},
	"security_state_merged": {},
	"candidate_promoted": {},
	"store_reopened": {},
	"rollback_started": {},
}

func (j postgresRestoreJournal) validate() error {
	if j.Version != postgresRestoreJournalVersion {
		return fmt.Errorf("unsupported PostgreSQL restore journal version %d", j.Version)
	}
	for field, value := range map[string]string{
		"target_database": j.TargetDatabase,
		"candidate_database": j.CandidateDatabase,
		"retained_database": j.RetainedDatabase,
	} {
		if !postgresRestoreDatabaseNamePattern.MatchString(value) {
			return fmt.Errorf("invalid PostgreSQL restore journal %s", field)
		}
	}
	if strings.TrimSpace(j.AppUsername) == "" || len(j.AppUsername) > 128 {
		return errors.New("invalid PostgreSQL restore journal app_username")
	}
	if j.TargetDatabase == j.CandidateDatabase || j.TargetDatabase == j.RetainedDatabase ||
		j.CandidateDatabase == j.RetainedDatabase {
		return errors.New("PostgreSQL restore journal database names must be distinct")
	}
	// The online restore path derives both auxiliary names from one random
	// 64-bit suffix. Requiring that exact relationship prevents a valid-looking
	// journal from referring to an unrelated database on startup recovery.
	candidatePrefix := j.TargetDatabase + "_restore_"
	retainedPrefix := j.TargetDatabase + "_before_restore_"
	if !strings.HasPrefix(j.CandidateDatabase, candidatePrefix) ||
		!strings.HasPrefix(j.RetainedDatabase, retainedPrefix) {
		return errors.New("PostgreSQL restore journal auxiliary database names do not match target")
	}
	candidateSuffix := strings.TrimPrefix(j.CandidateDatabase, candidatePrefix)
	retainedSuffix := strings.TrimPrefix(j.RetainedDatabase, retainedPrefix)
	if len(candidateSuffix) != 16 || candidateSuffix != retainedSuffix {
		return errors.New("PostgreSQL restore journal auxiliary database suffixes do not match")
	}
	for _, ch := range candidateSuffix {
		if ch < '0' || ch > '9' {
			if ch < 'a' || ch > 'f' {
				return errors.New("PostgreSQL restore journal auxiliary database suffix is invalid")
			}
		}
	}
	if _, ok := postgresRestoreJournalStages[j.Stage]; !ok {
		return fmt.Errorf("invalid PostgreSQL restore journal stage %q", j.Stage)
	}
	if j.UpdatedAt.IsZero() {
		return errors.New("PostgreSQL restore journal updated_at is required")
	}
	return nil
}

func postgresRestoreJournalPath(backupDir string) string {
	return filepath.Join(backupDir, postgresRestoreJournalFile)
}

// writePostgresRestoreJournal atomically replaces the journal and fsyncs both
// file and containing directory so a completed stage survives process failure.
func writePostgresRestoreJournal(backupDir string, journal postgresRestoreJournal) error {
	if err := journal.validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return fmt.Errorf("create PostgreSQL restore journal directory: %w", err)
	}
	dir, err := os.Open(backupDir)
	if err != nil {
		return fmt.Errorf("open PostgreSQL restore journal directory: %w", err)
	}
	defer dir.Close()

	tmp, err := os.CreateTemp(backupDir, ".postgres-restore-journal-*")
	if err != nil {
		return fmt.Errorf("create PostgreSQL restore journal temporary file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure PostgreSQL restore journal: %w", err)
	}
	if err := json.NewEncoder(tmp).Encode(journal); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("encode PostgreSQL restore journal: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync PostgreSQL restore journal: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close PostgreSQL restore journal: %w", err)
	}
	if err := os.Rename(tmpName, postgresRestoreJournalPath(backupDir)); err != nil {
		return fmt.Errorf("publish PostgreSQL restore journal: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync PostgreSQL restore journal directory: %w", err)
	}
	return nil
}

func readPostgresRestoreJournal(backupDir string) (*postgresRestoreJournal, error) {
	path := postgresRestoreJournalPath(backupDir)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat PostgreSQL restore journal: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 ||
		info.Size() > maxPostgresRestoreJournalSize {
		return nil, errors.New("PostgreSQL restore journal is not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open PostgreSQL restore journal: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, maxPostgresRestoreJournalSize))
	decoder.DisallowUnknownFields()
	var journal postgresRestoreJournal
	if err := decoder.Decode(&journal); err != nil {
		return nil, fmt.Errorf("decode PostgreSQL restore journal: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("PostgreSQL restore journal contains trailing data")
	}
	if err := journal.validate(); err != nil {
		return nil, err
	}
	return &journal, nil
}

func removePostgresRestoreJournal(backupDir string) error {
	path := postgresRestoreJournalPath(backupDir)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove PostgreSQL restore journal: %w", err)
	}
	dir, err := os.Open(backupDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open PostgreSQL restore journal directory: %w", err)
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync PostgreSQL restore journal removal: %w", err)
	}
	return nil
}
