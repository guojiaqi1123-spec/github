// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package auth

import (
	"bytes"
	"testing"
	"time"

	"github.com/larksuite/cli/internal/core"
	"github.com/larksuite/cli/internal/httpmock"
)

func TestTokenStatusUsesRefreshAheadWindow(t *testing.T) {
	now := time.Now().UnixMilli()
	token := &StoredUAToken{
		ExpiresAt:        now + int64(61*time.Minute/time.Millisecond),
		RefreshExpiresAt: now + int64(24*time.Hour/time.Millisecond),
	}
	if got := TokenStatus(token); got != "valid" {
		t.Fatalf("TokenStatus outside refresh window = %q, want valid", got)
	}

	token.ExpiresAt = now + int64(59*time.Minute/time.Millisecond)
	if got := TokenStatus(token); got != "needs_refresh" {
		t.Fatalf("TokenStatus inside refresh window = %q, want needs_refresh", got)
	}
}

func TestRefreshFailureKeepsStillValidAccessToken(t *testing.T) {
	now := time.Now().UnixMilli()
	stored := &StoredUAToken{
		UserOpenId:       "ou_test",
		AppId:            "cli_test",
		AccessToken:      "still-valid-access",
		RefreshToken:     "refresh-token",
		ExpiresAt:        now + int64(30*time.Minute/time.Millisecond),
		RefreshExpiresAt: now + int64(24*time.Hour/time.Millisecond),
	}

	reg := &httpmock.Registry{}
	t.Cleanup(func() { reg.Verify(t) })
	reg.Register(&httpmock.Stub{
		Method: "POST",
		URL:    PathOAuthTokenV2,
		Body: map[string]interface{}{
			"code": 99991671,
			"msg":  "token format error",
		},
	})

	var errOut bytes.Buffer
	got, err := doRefreshToken(httpmock.NewClient(reg), UATCallOptions{
		UserOpenId: stored.UserOpenId,
		AppId:      stored.AppId,
		AppSecret:  "secret",
		Domain:     core.BrandFeishu,
		ErrOut:     &errOut,
	}, stored)
	if err != nil {
		t.Fatalf("doRefreshToken() error: %v", err)
	}
	if got != stored {
		t.Fatalf("doRefreshToken() returned %p, want original stored token %p", got, stored)
	}
	if !bytes.Contains(errOut.Bytes(), []byte("keeping existing access token until expiry")) {
		t.Fatalf("expected keep-token warning, got %q", errOut.String())
	}
}

func TestRetryableRefreshFailureKeepsStillValidAccessToken(t *testing.T) {
	now := time.Now().UnixMilli()
	stored := &StoredUAToken{
		UserOpenId:       "ou_test",
		AppId:            "cli_test",
		AccessToken:      "still-valid-access",
		RefreshToken:     "refresh-token",
		ExpiresAt:        now + int64(30*time.Minute/time.Millisecond),
		RefreshExpiresAt: now + int64(24*time.Hour/time.Millisecond),
	}

	reg := &httpmock.Registry{}
	t.Cleanup(func() { reg.Verify(t) })
	for i := 0; i < 2; i++ {
		reg.Register(&httpmock.Stub{
			Method: "POST",
			URL:    PathOAuthTokenV2,
			Body: map[string]interface{}{
				"code": 20050,
				"msg":  "refresh server error",
			},
		})
	}

	var errOut bytes.Buffer
	got, err := doRefreshToken(httpmock.NewClient(reg), UATCallOptions{
		UserOpenId: stored.UserOpenId,
		AppId:      stored.AppId,
		AppSecret:  "secret",
		Domain:     core.BrandFeishu,
		ErrOut:     &errOut,
	}, stored)
	if err != nil {
		t.Fatalf("doRefreshToken() error: %v", err)
	}
	if got != stored {
		t.Fatalf("doRefreshToken() returned %p, want original stored token %p", got, stored)
	}
	if !bytes.Contains(errOut.Bytes(), []byte("refresh failed after retry")) ||
		!bytes.Contains(errOut.Bytes(), []byte("keeping existing access token until expiry")) {
		t.Fatalf("expected retry keep-token warning, got %q", errOut.String())
	}
}

func TestRefreshFailureClearsUnusableRefreshToken(t *testing.T) {
	t.Setenv("LARKSUITE_CLI_CONFIG_DIR", t.TempDir())
	t.Setenv("LARKSUITE_CLI_DATA_DIR", t.TempDir())

	now := time.Now().UnixMilli()
	stored := &StoredUAToken{
		UserOpenId:       "ou_revoked",
		AppId:            "cli_revoked",
		AccessToken:      "still-valid-access",
		RefreshToken:     "refresh-token",
		ExpiresAt:        now + int64(30*time.Minute/time.Millisecond),
		RefreshExpiresAt: now + int64(24*time.Hour/time.Millisecond),
	}
	if err := SetStoredToken(stored); err != nil {
		t.Fatalf("SetStoredToken() error: %v", err)
	}

	reg := &httpmock.Registry{}
	t.Cleanup(func() { reg.Verify(t) })
	reg.Register(&httpmock.Stub{
		Method: "POST",
		URL:    PathOAuthTokenV2,
		Body: map[string]interface{}{
			"code": 20064,
			"msg":  "refresh token revoked",
		},
	})

	var errOut bytes.Buffer
	got, err := doRefreshToken(httpmock.NewClient(reg), UATCallOptions{
		UserOpenId: stored.UserOpenId,
		AppId:      stored.AppId,
		AppSecret:  "secret",
		Domain:     core.BrandFeishu,
		ErrOut:     &errOut,
	}, stored)
	if err != nil {
		t.Fatalf("doRefreshToken() error: %v", err)
	}
	if got != nil {
		t.Fatalf("doRefreshToken() returned %p, want nil", got)
	}
	if found := GetStoredToken(stored.AppId, stored.UserOpenId); found != nil {
		t.Fatalf("GetStoredToken() after revoked refresh = %#v, want nil", found)
	}
	if !bytes.Contains(errOut.Bytes(), []byte("clearing token")) {
		t.Fatalf("expected clearing warning, got %q", errOut.String())
	}
}
