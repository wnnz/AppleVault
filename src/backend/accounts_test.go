package backend

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"AppleVault/src/backend/internal/ipatool/appstore"
)

func TestAccountIDNormalizesEmail(t *testing.T) {
	first := accountIDForEmail(" User@Example.COM ")
	second := accountIDForEmail("user@example.com")
	if first != second || len(first) != 32 {
		t.Fatalf("expected stable normalized account ID, got %q and %q", first, second)
	}
	if first == accountIDForEmail("other@example.com") {
		t.Fatal("different accounts must have different IDs")
	}
}

func TestRegionFromStoreFront(t *testing.T) {
	if got := regionFromStoreFront("143465-2,34"); got != "CN" {
		t.Fatalf("expected CN, got %q", got)
	}
	if got := regionFromStoreFront("unknown"); got != "" {
		t.Fatalf("unknown storefront should be empty, got %q", got)
	}
}

func TestLegacyAccountRegistration(t *testing.T) {
	registry := registryFromLegacyAccount(appstore.Account{
		Name: "Legacy", Email: "legacy@example.com", StoreFront: "143441-1,29",
	}, 42)
	if registry.ActiveAccountID != legacyAccountID || len(registry.Accounts) != 1 {
		t.Fatalf("unexpected legacy registry: %#v", registry)
	}
	item := registry.Accounts[0]
	if !item.Legacy || item.Region != "US" || item.LastUsed != 42 {
		t.Fatalf("unexpected legacy account: %#v", item)
	}
}

func TestAccountsOrderAndFallback(t *testing.T) {
	app := &App{accounts: accountRegistry{
		ActiveAccountID: "older",
		Accounts: []storedAccount{
			{ID: "newer", Email: "new@example.com", LastUsed: 20},
			{ID: "older", Email: "old@example.com", LastUsed: 10},
		},
	}}
	accounts := app.GetAccounts()
	if len(accounts) != 2 || accounts[0].ID != "older" || !accounts[0].Active || accounts[1].ID != "newer" {
		t.Fatalf("unexpected account order: %#v", accounts)
	}
	if got := mostRecentlyUsedAccountID(app.accounts.Accounts); got != "newer" {
		t.Fatalf("expected newer fallback, got %q", got)
	}
}

func TestAccountRegistryPersistenceAndStorageIsolation(t *testing.T) {
	app := &App{dataDirOverride: t.TempDir(), accounts: accountRegistry{
		ActiveAccountID: "one",
		Accounts:        []storedAccount{{ID: "one", Email: "one@example.com", LastUsed: 1}},
	}}
	app.accountMu.Lock()
	if err := app.saveAccountsLocked(); err != nil {
		app.accountMu.Unlock()
		t.Fatal(err)
	}
	app.accountMu.Unlock()
	app.accountMu.Lock()
	app.accounts.Accounts[0].Name = "Updated"
	if err := app.saveAccountsLocked(); err != nil {
		app.accountMu.Unlock()
		t.Fatal(err)
	}
	app.accountMu.Unlock()
	data, err := json.Marshal(app.accounts)
	if err != nil || len(data) == 0 {
		t.Fatal("registry should marshal")
	}
	loaded := &App{dataDirOverride: app.dataDirOverride}
	loaded.initializeAccounts()
	if loaded.activeAccountID() != "one" || len(loaded.GetAccounts()) != 1 || loaded.GetAccounts()[0].Name != "Updated" {
		t.Fatalf("unexpected loaded registry: %#v", loaded.accounts)
	}

	firstDir, firstService := app.accountStorage("one", false)
	secondDir, secondService := app.accountStorage("two", false)
	if firstDir == secondDir || firstService == secondService {
		t.Fatal("account credential storage must be isolated")
	}
	if filepath.Base(firstDir) != "one" {
		t.Fatalf("unexpected account directory: %q", firstDir)
	}
}

func TestDownloadTaskAccountIDIsBackwardCompatible(t *testing.T) {
	created := newDownloadTask("account-one", "new", "Example", "com.example", 1, "1.0", "100", "1 MB", "iphone")
	if created.AccountID != "account-one" {
		t.Fatalf("new task should bind its account, got %q", created.AccountID)
	}
	if created.Platform != "iphone" {
		t.Fatalf("new task should bind its platform, got %q", created.Platform)
	}

	var legacy DownloadTask
	if err := json.Unmarshal([]byte(`{"id":"legacy","status":"completed"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.AccountID != "" {
		t.Fatalf("legacy task should have no account ID, got %q", legacy.AccountID)
	}
}

func TestRetryDownloadTaskKeepsOriginalAccount(t *testing.T) {
	source := &DownloadTask{
		ID: "old", AccountID: "original-account", AppName: "Example", BundleID: "com.example",
		AppID: 1, Version: "1.0", VersionID: "100", FileSize: "1 MB", Platform: "ipad", Status: "error",
	}
	retry, err := retryDownloadTaskFrom(source, "new", "current-account", "iphone")
	if err != nil {
		t.Fatal(err)
	}
	if retry.AccountID != "original-account" || retry.ID != "new" {
		t.Fatalf("retry lost original account: %#v", retry)
	}
	if retry.Platform != "ipad" {
		t.Fatalf("retry should keep original platform ipad, got %q", retry.Platform)
	}

	legacySource := &DownloadTask{
		ID: "old-legacy", AccountID: "original-account", AppName: "Example", BundleID: "com.example",
		AppID: 1, Version: "1.0", VersionID: "100", FileSize: "1 MB", Status: "canceled",
	}
	fallbackRetry, err := retryDownloadTaskFrom(legacySource, "new-2", "current-account", "iphone")
	if err != nil {
		t.Fatal(err)
	}
	if fallbackRetry.Platform != "iphone" {
		t.Fatalf("retry without platform should fall back to iphone, got %q", fallbackRetry.Platform)
	}
}

func TestRemoveAccountSucceedsWhenCredentialsMissingOrProxyInvalid(t *testing.T) {
	app := NewApp()
	app.dataDirOverride = t.TempDir()
	app.settings.EnableProxy = true
	app.settings.ProxyUrl = "://bad-proxy"

	app.accountMu.Lock()
	app.accounts = accountRegistry{
		ActiveAccountID: "one",
		Accounts: []storedAccount{
			{ID: "one", Email: "one@example.com", LastUsed: 20},
			{ID: "two", Email: "two@example.com", LastUsed: 10},
		},
	}
	app.syncCachedAccountLocked()
	if err := app.saveAccountsLocked(); err != nil {
		app.accountMu.Unlock()
		t.Fatal(err)
	}
	app.accountMu.Unlock()

	next, err := app.RemoveAccount("one")
	if err != nil {
		t.Fatalf("RemoveAccount failed: %v", err)
	}
	if next.ID != "two" || !next.Active {
		t.Fatalf("expected account two to become active, got %#v", next)
	}
	accounts := app.GetAccounts()
	if len(accounts) != 1 || accounts[0].ID != "two" {
		t.Fatalf("expected only account two remaining, got %#v", accounts)
	}
}

func TestRemoveAccountCancelsOwnTasksBeforeOtherAccounts(t *testing.T) {
	app := NewApp()
	app.dataDirOverride = t.TempDir()

	app.accountMu.Lock()
	app.accounts = accountRegistry{
		ActiveAccountID: "one",
		Accounts: []storedAccount{
			{ID: "one", Email: "one@example.com", LastUsed: 20},
			{ID: "two", Email: "two@example.com", LastUsed: 10},
		},
	}
	app.syncCachedAccountLocked()
	if err := app.saveAccountsLocked(); err != nil {
		app.accountMu.Unlock()
		t.Fatal(err)
	}
	app.accountMu.Unlock()

	ctx1, cancel1 := context.WithCancel(context.Background())
	done1 := make(chan struct{})
	go func() {
		<-ctx1.Done()
		close(done1)
	}()

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	done2 := make(chan struct{})

	task1 := newDownloadTask("one", "task-acc1", "AppOne", "com.one", 1, "1.0", "1", "10 MB", "iphone")
	task1.Status = "downloading"
	task2 := newDownloadTask("two", "task-acc2", "AppTwo", "com.two", 2, "1.0", "2", "10 MB", "iphone")
	task2.Status = "downloading"

	app.tasksMu.Lock()
	app.ensureTaskMapsLocked()
	app.tasks = []*DownloadTask{task1, task2}
	app.taskCancels[task1.ID] = cancel1
	app.taskDone[task1.ID] = done1
	app.taskCancels[task2.ID] = cancel2
	app.taskDone[task2.ID] = done2
	app.tasksMu.Unlock()

	if _, err := app.RemoveAccount("one"); err != nil {
		t.Fatalf("RemoveAccount failed: %v", err)
	}

	if ctx1.Err() == nil {
		t.Fatal("expected removed account's task context to be canceled")
	}
	if ctx2.Err() != nil {
		t.Fatal("other account's task context must not be canceled")
	}

	app.tasksMu.RLock()
	defer app.tasksMu.RUnlock()
	if task1.Status != "canceled" || task1.Speed != "账号已移除" {
		t.Fatalf("unexpected removed account task state: %+v", task1)
	}
	if task2.Status != "downloading" {
		t.Fatalf("other account task should stay downloading, got %+v", task2)
	}
}

func TestCleanupAccountCredentialsRemovesLegacyFiles(t *testing.T) {
	app := NewApp()
	app.dataDirOverride = t.TempDir()

	configDir, _ := app.accountStorage(legacyAccountID, true)
	if err := os.MkdirAll(configDir, 0700); err != nil {
		t.Fatal(err)
	}

	removedFiles := []string{ipatoolCookieFile, "account", "kbsync-v1", "anisette-v4", "kbsync_cache"}
	for _, name := range removedFiles {
		if err := os.WriteFile(filepath.Join(configDir, name), []byte("secret"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	keepPath := filepath.Join(configDir, "unrelated.txt")
	if err := os.WriteFile(keepPath, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	app.cleanupAccountCredentials(legacyAccountID, true)

	for _, name := range removedFiles {
		if _, err := os.Stat(filepath.Join(configDir, name)); !os.IsNotExist(err) {
			t.Fatalf("expected legacy credential file %q to be removed, stat err=%v", name, err)
		}
	}
	if _, err := os.Stat(keepPath); err != nil {
		t.Fatalf("unrelated file should remain untouched: %v", err)
	}
}

func TestRemoveAccountConcurrentDoesNotPanic(t *testing.T) {
	app := NewApp()
	app.dataDirOverride = t.TempDir()

	app.accountMu.Lock()
	app.accounts = accountRegistry{
		ActiveAccountID: "only",
		Accounts:        []storedAccount{{ID: "only", Email: "only@example.com", LastUsed: 1}},
	}
	app.syncCachedAccountLocked()
	if err := app.saveAccountsLocked(); err != nil {
		app.accountMu.Unlock()
		t.Fatal(err)
	}
	app.accountMu.Unlock()

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, errs[idx] = app.RemoveAccount("only")
		}(i)
	}
	close(start)
	wg.Wait()

	successCount := 0
	for _, err := range errs {
		if err == nil {
			successCount++
		}
	}
	if successCount != 1 {
		t.Fatalf("expected exactly one concurrent RemoveAccount to succeed, got %d (errs=%v)", successCount, errs)
	}
	if got := app.GetAccounts(); len(got) != 0 {
		t.Fatalf("expected empty account list after removal, got %+v", got)
	}
}
