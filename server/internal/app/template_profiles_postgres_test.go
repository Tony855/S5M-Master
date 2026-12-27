package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	postgresstore "s5m-server/internal/persistence/postgres"
)

func TestPostgresTemplateProfileRepositoryLifecycleAndConcurrentPublish(t *testing.T) {
	if os.Getenv("S5M_TEST_DATABASE_URL") == "" || os.Getenv("S5M_TEST_APP_DATABASE_URL") == "" {
		t.Skip("template profile repository test requires isolated PostgreSQL test credentials")
	}
	store, err := openTestStore(t, t.TempDir())
	if err != nil { t.Fatalf("open isolated PostgreSQL store: %v", err) }
	repo := postgresstore.NewTemplateProfileRepository(store.db.DB)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := repo.Create(ctx, postgresstore.TemplateProfile{
		TemplateID: "profile-concurrency", DisplayName: "并发测试模板",
		PlatformScope: "linux_container", DraftYAML: "mixed-port: 7890\n",
	}); err != nil { t.Fatalf("create profile: %v", err) }
	if err := repo.SaveDraft(ctx, "profile-concurrency", "mixed-port: 7891\n"); err != nil {
		t.Fatalf("save draft: %v", err)
	}
	validatedDraft, err := repo.Get(ctx, "profile-concurrency")
	if err != nil {
		t.Fatalf("get profile: %v", err)
	}
	if err := repo.SaveDraft(ctx, "profile-concurrency", "mixed-port: 7892\\n"); err != nil {
		t.Fatalf("concurrently replace validated draft: %v", err)
	}
	if _, err := repo.PublishDraft(ctx, "profile-concurrency", validatedDraft.DraftYAML, "stale"); !errors.Is(err, postgresstore.ErrTemplateDraftChanged) {
		t.Fatalf("publishing stale draft error=%v, want ErrTemplateDraftChanged", err)
	}

	const writers = 8
	start := make(chan struct{})
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := repo.Publish(ctx, "profile-concurrency", fmt.Sprintf("mixed-port: %d\n", 7900+i), fmt.Sprintf("writer-%d", i)); err != nil {
				errs <- fmt.Errorf("writer %d: %w", i, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs { t.Errorf("concurrent publish failed: %v", err) }

	profile, err := repo.Get(ctx, "profile-concurrency")
	if err != nil { t.Fatalf("read profile after concurrent publish: %v", err) }
	if profile.CurrentVersion != writers { t.Fatalf("current version=%d, want %d", profile.CurrentVersion, writers) }
	versions, err := repo.ListVersions(ctx, "profile-concurrency")
	if err != nil { t.Fatalf("list versions: %v", err) }
	if len(versions) != writers { t.Fatalf("version count=%d, want %d", len(versions), writers) }
	for i, version := range versions {
		want := writers-i
		if version.Version != want { t.Fatalf("versions[%d]=%d, want %d", i, version.Version, want) }
		if len(version.SHA256) != 64 { t.Fatalf("version %d has invalid SHA-256 %q", version.Version, version.SHA256) }
	}

	if _, err := store.db.ExecContext(ctx, "INSERT INTO node_template_bindings (machine_code, template_version, config_sha256, source, updated_at, template_id) VALUES (?,1,?,?,CURRENT_TIMESTAMP,?)", "profile-repository-test-agent", "test-hash", "template", "profile-concurrency"); err != nil {
		t.Fatalf("create template binding fixture: %v", err)
	}
	if err := repo.DeleteVersion(ctx, "profile-concurrency", 1); !errors.Is(err, postgresstore.ErrTemplateVersionInUse) {
		t.Fatalf("deleting bound version error=%v, want ErrTemplateVersionInUse", err)
	}
	if err := repo.Delete(ctx, "profile-concurrency"); !errors.Is(err, postgresstore.ErrTemplateProfileInUse) {
		t.Fatalf("deleting bound profile error=%v, want ErrTemplateProfileInUse", err)
	}
	if err := repo.DeleteVersion(ctx, "profile-concurrency", writers); !errors.Is(err, postgresstore.ErrTemplateVersionCurrent) {
		t.Fatalf("deleting current version error=%v, want ErrTemplateVersionCurrent", err)
	}
	if err := repo.Delete(ctx, "default"); !errors.Is(err, postgresstore.ErrTemplateProfileDefault) {
		t.Fatalf("deleting default profile error=%v, want ErrTemplateProfileDefault", err)
	}
	if _, err := store.db.ExecContext(ctx, "DELETE FROM node_template_bindings WHERE machine_code=?", "profile-repository-test-agent"); err != nil {
		t.Fatalf("remove template binding fixture: %v", err)
	}
	if err := repo.DeleteVersion(ctx, "profile-concurrency", 1); err != nil {
		t.Fatalf("delete unbound historical version: %v", err)
	}
	if err := repo.Delete(ctx, "profile-concurrency"); err != nil {
		t.Fatalf("delete unbound profile: %v", err)
	}
	if _, err := repo.Get(ctx, "profile-concurrency"); !errors.Is(err, postgresstore.ErrTemplateProfileNotFound) {
		t.Fatalf("get deleted profile error=%v, want ErrTemplateProfileNotFound", err)
	}
}


// TestPostgresTemplateProfileBindingSerializesWithDeletion verifies that
// binding and historical-version deletion serialize on the same profile row.
func TestPostgresTemplateProfileBindingSerializesWithDeletion(t *testing.T) {
	if os.Getenv("S5M_TEST_DATABASE_URL") == "" || os.Getenv("S5M_TEST_APP_DATABASE_URL") == "" {
		t.Skip("template profile binding race test requires isolated PostgreSQL test credentials")
	}
	store, err := openTestStore(t, t.TempDir())
	if err != nil {
		t.Fatalf("open isolated PostgreSQL store: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	repo := store.TemplateProfiles()
	if err := repo.Create(ctx, postgresstore.TemplateProfile{
		TemplateID: "profile-binding-race", DisplayName: "绑定并发测试", PlatformScope: "any",
	}); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	if _, err := repo.Publish(ctx, "profile-binding-race", "mixed-port: 7890\n", "v1"); err != nil {
		t.Fatalf("publish v1: %v", err)
	}
	if _, err := repo.Publish(ctx, "profile-binding-race", "mixed-port: 7891\n", "v2"); err != nil {
		t.Fatalf("publish v2: %v", err)
	}
	configHash := fmt.Sprintf("%x", sha256.Sum256([]byte("device config")))
	start := make(chan struct{})
	bindDone := make(chan error, 1)
	deleteDone := make(chan error, 1)
	go func() {
		<-start
		bindDone <- repo.Bind(ctx, "profile-binding-race-agent", "profile-binding-race", 1, configHash)
	}()
	go func() {
		<-start
		deleteDone <- repo.DeleteVersion(ctx, "profile-binding-race", 1)
	}()
	close(start)
	bindErr, deleteErr := <-bindDone, <-deleteDone
	switch {
	case bindErr == nil && errors.Is(deleteErr, postgresstore.ErrTemplateVersionInUse):
		if _, err := store.db.ExecContext(ctx, "DELETE FROM node_template_bindings WHERE machine_code=?", "profile-binding-race-agent"); err != nil {
			t.Fatalf("remove binding fixture: %v", err)
		}
	case errors.Is(bindErr, postgresstore.ErrTemplateVersionNotFound) && deleteErr == nil:
		// Deletion acquired the profile lock first; the later binding correctly
		// observed that the historical version no longer exists.
	default:
		t.Fatalf("unexpected bind/delete race result: bind=%v delete=%v", bindErr, deleteErr)
	}
	if err := repo.Delete(ctx, "profile-binding-race"); err != nil {
		t.Fatalf("delete unbound profile: %v", err)
	}
}
