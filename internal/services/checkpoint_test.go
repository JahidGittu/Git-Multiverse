package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckpoint_SaveRestoreUntrackedAndAutoGC(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", tmpHome)

	repoDir := filepath.Join(tmpHome, "Projects", "ckpt-demo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "config", "user.name", "Ckpt Dev")
	runGitTestCmd(t, repoDir, "config", "user.email", "ckpt@real.dev")
	_ = os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte(".env\n"), 0644)
	_ = os.WriteFile(filepath.Join(repoDir, "app.txt"), []byte("version-1\n"), 0644)
	_ = os.WriteFile(filepath.Join(repoDir, ".env"), []byte("SECRET_STAY_SAFE=1\n"), 0600)
	runGitTestCmd(t, repoDir, "add", ".gitignore", "app.txt")
	runGitTestCmd(t, repoDir, "commit", "-m", "initial commit")

	headBefore := runGitTestCmd(t, repoDir, "rev-parse", "HEAD")

	// Pre-AI edits: modify app.txt + add draft.txt (untracked non-ignored)
	_ = os.WriteFile(filepath.Join(repoDir, "app.txt"), []byte("good-working-edit\n"), 0644)
	_ = os.WriteFile(filepath.Join(repoDir, "draft.txt"), []byte("draft notes\n"), 0644)

	cp1, err := CreateCheckpoint(repoDir, "Before AI refactor", false)
	if err != nil || cp1 == nil {
		t.Fatalf("CreateCheckpoint failed: %v", err)
	}
	if headAfter := runGitTestCmd(t, repoDir, "rev-parse", "HEAD"); headAfter != headBefore {
		t.Fatalf("checkpoint mutated HEAD: before=%s after=%s", headBefore, headAfter)
	}

	// Simulate destructive AI edits: overwrite app.txt, delete draft.txt, add ai_junk.ts
	_ = os.WriteFile(filepath.Join(repoDir, "app.txt"), []byte("BROKEN AI CODE\n"), 0644)
	_ = os.Remove(filepath.Join(repoDir, "draft.txt"))
	_ = os.WriteFile(filepath.Join(repoDir, "ai_junk.ts"), []byte("broken();\n"), 0644)

	res, err := RestoreCheckpoint(repoDir, cp1.ID)
	if err != nil {
		t.Fatalf("RestoreCheckpoint failed: %v", err)
	}
	if res.SafetyUndoRef == "" || res.RemovedUntracked < 1 {
		t.Fatalf("expected SafetyUndoRef and removed AI junk file, got %+v", res)
	}

	appBytes, _ := os.ReadFile(filepath.Join(repoDir, "app.txt"))
	if strings.TrimSpace(string(appBytes)) != "good-working-edit" {
		t.Fatalf("expected restored app.txt == 'good-working-edit', got %q", string(appBytes))
	}
	draftBytes, _ := os.ReadFile(filepath.Join(repoDir, "draft.txt"))
	if strings.TrimSpace(string(draftBytes)) != "draft notes" {
		t.Fatalf("expected untracked draft.txt restored cleanly, got %q", string(draftBytes))
	}
	if _, junkErr := os.Lstat(filepath.Join(repoDir, "ai_junk.ts")); !os.IsNotExist(junkErr) {
		t.Fatalf("expected AI-created untracked junk file ai_junk.ts to be removed")
	}
	// Crucial invariant: ignored .env must remain intact on disk and never deleted!
	envBytes, _ := os.ReadFile(filepath.Join(repoDir, ".env"))
	if !strings.Contains(string(envBytes), "SECRET_STAY_SAFE=1") {
		t.Fatalf("RestoreCheckpoint unexpectedly modified or deleted ignored .env!")
	}

	// Verify auto-GC caps checkpoints cleanly at maxCheckpointsPerRepo (20)
	for i := 0; i < 23; i++ {
		if _, err := CreateCheckpoint(repoDir, "burst checkpoint", false); err != nil {
			t.Fatalf("burst checkpoint #%d failed: %v", i, err)
		}
	}
	listed, err := ListCheckpoints(repoDir)
	if err != nil {
		t.Fatalf("ListCheckpoints failed: %v", err)
	}
	if len(listed) > maxCheckpointsPerRepo {
		t.Fatalf("expected checkpoint auto-GC cap <= %d, got %d", maxCheckpointsPerRepo, len(listed))
	}
}

func TestSuggestCommitMessage_SecretRedactionAndTimeoutCircuitBreaker(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)

	repoDir := filepath.Join(tmpHome, "Projects", "suggest-demo")
	_ = os.MkdirAll(filepath.Join(repoDir, "auth"), 0755)
	runGitTestCmd(t, "", "init", repoDir)
	runGitTestCmd(t, repoDir, "config", "user.name", "Sugg Tester")
	runGitTestCmd(t, repoDir, "config", "user.email", "sugg@real.dev")
	_ = os.WriteFile(filepath.Join(repoDir, "auth", "login.go"), []byte("package auth\nconst secretKey = \"ghp_1234567890abcdef1234567890\"\n"), 0644)
	runGitTestCmd(t, repoDir, "add", "auth/login.go")

	// Test slow LLM hits configurable GITM_LLM_TIMEOUT circuit breaker and cleanly returns scrubbed heuristic draft
	t.Setenv("GITM_LLM_TIMEOUT", "1s")
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2500 * time.Millisecond)
	}))
	defer slowSrv.Close()
	t.Setenv("GITM_LLM_API_URL", slowSrv.URL)
	t.Setenv("GITM_LLM_API_KEY", "dummy-local-test")

	res, err := SuggestCommitMessage(context.Background(), repoDir)
	if err != nil {
		t.Fatalf("SuggestCommitMessage fallback failed: %v", err)
	}
	if strings.Contains(res.RedactedDiffPreview, "ghp_123456") {
		t.Fatalf("expected secret token redacted before LLM call, got %q", res.RedactedDiffPreview)
	}
	if !res.TimedOut || res.Provider != "heuristic" || res.Message == "" {
		t.Fatalf("expected timeout circuit-breaker fallback to heuristic, got %+v", res)
	}

	// Test healthy Ollama/BYOK mock returns suggested commit subject
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"content": "feat(auth): validate session token on login"}},
			},
		})
	}))
	defer okSrv.Close()
	t.Setenv("GITM_LLM_API_URL", okSrv.URL)
	res2, err := SuggestCommitMessage(context.Background(), repoDir)
	if err != nil || res2.Provider != "byok" || res2.Message != "feat(auth): validate session token on login" {
		t.Fatalf("expected clean BYOK suggestion, got %+v err=%v", res2, err)
	}
}
