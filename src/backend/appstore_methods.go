package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"AppleVault/src/backend/internal/ipatool/appstore"
)

func (a *App) GetAccountInfo() (AccountInfo, error) {
	accountID := a.activeAccountID()
	if accountID == "" {
		return AccountInfo{}, nil
	}
	item, ok := a.accountByID(accountID)
	if !ok {
		return AccountInfo{}, nil
	}
	ctx, cleanup := a.startPurchaseCommandContext()
	defer cleanup()
	if err := ctx.Err(); err != nil {
		return AccountInfo{}, err
	}
	store, err := a.sharedAppStoreForAccount(accountID)
	if err != nil {
		return AccountInfo{}, err
	}
	result, err := store.AccountInfo()
	if err != nil {
		return AccountInfo{}, err
	}

	return a.upsertAccount(result.Account, item.ID, item.Legacy)
}

func (a *App) Login(email, password, authCode string) (output LoginResult, resultErr error) {
	a.addDiagnosticSecrets(email, password, authCode)
	a.writeDiagnostic("login.start", map[string]interface{}{"has_auth_code": strings.TrimSpace(authCode) != ""})
	defer func() {
		fields := map[string]interface{}{"success": output.Success, "requires_2fa": output.Requires2FA}
		if output.ErrorMessage != "" {
			fields["error"] = output.ErrorMessage
		}
		if resultErr != nil {
			fields["error"] = resultErr.Error()
		}
		a.writeDiagnostic("login.complete", fields)
	}()
	ctx, cleanup := a.startSlottedCommandContext("login")
	defer cleanup()
	store, storageID, legacy, err := a.newAppStoreForLogin(ctx, email)
	if err != nil {
		return LoginResult{ErrorMessage: err.Error()}, nil
	}
	defer closeStoreIdleConnections(store)

	result, err := store.Login(appstore.LoginInput{
		Context: ctx, Email: email, Password: password, AuthCode: strings.TrimSpace(authCode),
	})
	if errors.Is(err, appstore.ErrAuthCodeRequired) {
		return LoginResult{Requires2FA: true, ErrorMessage: "Apple ID 或密码错误。若账号已开启双重认证且受信任设备收到了验证码，请在“双重认证验证码”栏中填入后重新登录"}, nil
	}
	if err != nil && authCode != "" && strings.Contains(err.Error(), "apple did not complete verification") {
		return LoginResult{ErrorMessage: "验证码错误或已过期，请在受信任设备上获取新的验证码后重新登录"}, nil
	}
	if err != nil {
		return LoginResult{ErrorMessage: authenticationErrorMessage(err)}, nil
	}

	account, err := a.upsertAccount(result.Account, storageID, legacy)
	if err != nil {
		return LoginResult{ErrorMessage: err.Error()}, nil
	}
	return LoginResult{Success: true, Account: account}, nil
}

func (a *App) Search(term string, limit int, platformValue string) (SearchResult, error) {
	ctx, cleanup := a.startSlottedCommandContext("search")
	defer cleanup()
	store, err := a.sharedAppStore()
	if err != nil {
		return SearchResult{}, err
	}
	platform, err := parseStorePlatform(platformValue)
	if err != nil {
		return SearchResult{}, err
	}

	accountID := a.activeAccountID()
	result, err := withAccountRetryContext(ctx, a, accountID, store, func(account appstore.Account) (appstore.SearchOutput, error) {
		out, err := store.Search(appstore.SearchInput{Context: ctx, Account: account, Term: term, Limit: int64(limit), Platform: platform})
		if err == nil {
			for _, item := range out.Results {
				a.rememberLookupApp(account.StoreFront, platform, item)
			}
		}
		return out, err
	})
	if err != nil {
		return SearchResult{}, err
	}
	return SearchResult{Count: result.Count, Apps: mapStoreApps(result.Results)}, nil
}

func (a *App) ListVersions(bundleID string, appID int64, platformValue string) (output VersionsResult, resultErr error) {
	var platform appstore.Platform
	if strings.TrimSpace(platformValue) != "" {
		var parseErr error
		platform, parseErr = parseStorePlatform(platformValue)
		if parseErr != nil {
			return VersionsResult{}, parseErr
		}
	}

	a.writeDiagnostic("history.start", map[string]interface{}{"bundle_id": bundleID, "app_id": appID, "platform": string(platform)})
	defer func() {
		fields := map[string]interface{}{"success": output.Success, "count": len(output.ExternalVersionIdentifiers)}
		if resultErr != nil {
			fields["error"] = resultErr.Error()
		}
		a.writeDiagnostic("history.complete", fields)
	}()

	ctx, cleanup := a.startSlottedCommandContext("versions")
	defer cleanup()

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		store, err := a.sharedAppStore()
		if err != nil {
			return VersionsResult{}, err
		}

		accountID := a.activeAccountID()
		var resolvedApp appstore.App
		result, err := withAccountRetryContext(ctx, a, accountID, store, func(account appstore.Account) (appstore.ListVersionsOutput, error) {
			item, err := a.resolveStoreAppCached(ctx, store, account, bundleID, appID, platform, false)
			if err != nil {
				return appstore.ListVersionsOutput{}, err
			}
			resolvedApp = item
			return store.ListVersions(appstore.ListVersionsInput{Context: ctx, Account: account, App: item, Platform: platform})
		})
		if err == nil {
			identifiers := result.ExternalVersionIdentifiers
			for left, right := 0, len(identifiers)-1; left < right; left, right = left+1, right-1 {
				identifiers[left], identifiers[right] = identifiers[right], identifiers[left]
			}
			resolvedBundleID := strings.TrimSpace(bundleID)
			if resolvedBundleID == "" {
				resolvedBundleID = resolvedApp.BundleID
			}
			cacheBundleID := resolvedApp.BundleID
			if cacheBundleID == "" {
				cacheBundleID = resolvedBundleID
			}
			return VersionsResult{
				BundleID:                   resolvedBundleID,
				AppID:                      resolvedApp.ID,
				AppName:                    resolvedApp.Name,
				ExternalVersionIdentifiers: identifiers,
				Metadata:                   a.getCachedVersionMetadataBatch(cacheBundleID, resolvedApp.ID, identifiers),
				Success:                    true,
			}, nil
		}

		lastErr = err
		a.writeDiagnostic("history.attempt_failed", map[string]interface{}{"attempt": attempt, "error": err.Error()})
		if ctx.Err() != nil || !isRetryableAppleResponse(err) || attempt == 3 {
			break
		}
		a.emitLog(fmt.Sprintf("[网络重试] 查询版本列表响应异常，正在自动重试 (%d/3)...", attempt))
		timer := time.NewTimer(time.Duration(attempt) * 400 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return VersionsResult{}, ctx.Err()
		case <-timer.C:
		}
	}
	return VersionsResult{}, lastErr
}

func isRetryableAppleResponse(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "http 500") ||
		strings.Contains(message, "empty or non-plist body") ||
		strings.Contains(message, "invalid response")
}

func (a *App) GetVersionMetadata(bundleID, versionID string, appID int64, platformValue string) (VersionMetadataResult, error) {
	if cached, ok := a.getCachedVersionMetadata(bundleID, appID, versionID); ok {
		return cached, nil
	}

	var platform appstore.Platform
	if strings.TrimSpace(platformValue) != "" {
		var parseErr error
		platform, parseErr = parseStorePlatform(platformValue)
		if parseErr != nil {
			return VersionMetadataResult{}, parseErr
		}
	}

	parentCtx, cleanup := a.startPurchaseCommandContext()
	defer cleanup()
	ctx, cancel := context.WithTimeout(parentCtx, 45*time.Second)
	defer cancel()

	store, err := a.sharedAppStore()
	if err != nil {
		return VersionMetadataResult{}, err
	}

	accountID := a.activeAccountID()
	var resolvedApp appstore.App
	result, err := withAccountRetryContext(ctx, a, accountID, store, func(account appstore.Account) (appstore.GetVersionMetadataOutput, error) {
		item, err := a.resolveStoreAppCached(ctx, store, account, bundleID, appID, platform, false)
		if err != nil {
			return appstore.GetVersionMetadataOutput{}, err
		}
		resolvedApp = item
		return store.GetVersionMetadata(appstore.GetVersionMetadataInput{Context: ctx, Account: account, App: item, VersionID: versionID, Platform: platform})
	})
	if err != nil {
		return VersionMetadataResult{}, err
	}

	releaseDate := "-"
	if !result.ReleaseDate.IsZero() {
		releaseDate = result.ReleaseDate.Format("2006-01-02")
	}
	output := VersionMetadataResult{
		ExternalVersionID: versionID,
		DisplayVersion:    result.DisplayVersion,
		ReleaseDate:       releaseDate,
		FileSize:          result.FileSize,
		DisplayFileSize:   formatBytes(result.FileSize),
		Success:           true,
	}

	cacheBundleID := resolvedApp.BundleID
	if cacheBundleID == "" {
		cacheBundleID = strings.TrimSpace(bundleID)
	}
	cacheAppID := resolvedApp.ID
	if cacheAppID <= 0 {
		cacheAppID = appID
	}
	a.putCachedVersionMetadata(cacheBundleID, cacheAppID, output)

	return output, nil
}

func (a *App) Purchase(bundleID, platformValue string) (PurchaseResult, error) {
	resolvedPlatform := strings.TrimSpace(platformValue)
	if resolvedPlatform == "" {
		resolvedPlatform = a.currentDownloadPlatform()
	}
	platform, err := parseStorePlatform(resolvedPlatform)
	if err != nil {
		return PurchaseResult{}, err
	}
	ctx, cleanup := a.startPurchaseCommandContext()
	defer cleanup()
	store, err := a.sharedAppStore()
	if err != nil {
		return PurchaseResult{}, err
	}

	accountID := a.activeAccountID()
	alreadyOwned := false
	_, err = withAccountRetryContext(ctx, a, accountID, store, func(account appstore.Account) (struct{}, error) {
		item, err := a.resolveStoreAppCached(ctx, store, account, bundleID, 0, platform, true)
		if err != nil {
			return struct{}{}, err
		}
		err = store.Purchase(appstore.PurchaseInput{Context: ctx, Account: account, App: item, Platform: platform})
		if errors.Is(err, appstore.ErrLicenseAlreadyExists) {
			alreadyOwned = true
			return struct{}{}, nil
		}
		return struct{}{}, err
	})
	if err != nil {
		return PurchaseResult{}, err
	}
	if !alreadyOwned {
		a.invalidateOwnedAppsCache(accountID)
	}
	return PurchaseResult{AlreadyOwned: alreadyOwned, Success: true}, nil
}

func (a *App) ListPurchases(page, limit int) (PurchasedResult, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > appstore.MaxOwnedAppsLimit {
		limit = appstore.MaxOwnedAppsLimit
	}
	ctx, cleanup := a.startPurchaseCommandContext()
	defer cleanup()
	store, err := a.sharedAppStore()
	if err != nil {
		return PurchasedResult{}, err
	}

	return listPurchasedPageContext(ctx, a, a.activeAccountID(), store, page, limit)
}

func listPurchasedPage(store appstore.AppStore, page, limit int) (PurchasedResult, error) {
	return listPurchasedPageContext(context.Background(), nil, "", store, page, limit)
}

func sliceOwnedAppsPage(apps []appstore.App, page, limit int) []appstore.App {
	if page < 1 || limit < 1 {
		return []appstore.App{}
	}
	start := (page - 1) * limit
	if start >= len(apps) {
		return []appstore.App{}
	}
	end := start + limit
	if end > len(apps) {
		end = len(apps)
	}
	return apps[start:end]
}

func listPurchasedPageContext(ctx context.Context, app *App, accountID string, store appstore.AppStore, page, limit int) (PurchasedResult, error) {
	if app != nil && accountID != "" {
		apps, err := app.loadOwnedAppsSnapshot(ctx, accountID, store, page == 1)
		if err != nil {
			return PurchasedResult{}, err
		}
		pageApps := sliceOwnedAppsPage(apps, page, limit)
		return PurchasedResult{
			Count: len(pageApps), TotalCount: len(apps), Page: page, Apps: mapStoreApps(pageApps),
		}, nil
	}

	result, err := withAccountRetryContext(ctx, app, accountID, store, func(account appstore.Account) (appstore.OwnedAppsOutput, error) {
		out, err := store.OwnedApps(appstore.OwnedAppsInput{Context: ctx, Account: account, Page: page, Limit: limit})
		if err == nil && app != nil {
			for _, item := range out.Results {
				app.rememberLookupApp(account.StoreFront, "", item)
				for _, p := range item.Platforms {
					if p != "" && p != appstore.PlatformUnknown {
						app.rememberLookupApp(account.StoreFront, p, item)
					}
				}
			}
		}
		return out, err
	})
	if err != nil {
		return PurchasedResult{}, err
	}
	return PurchasedResult{
		Count: result.Count, TotalCount: result.TotalCount, Page: result.Page, Apps: mapStoreApps(result.Results),
	}, nil
}
