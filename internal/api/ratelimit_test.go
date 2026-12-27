package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"joplin-go/internal/apperr"
)

func apiDoWithIP(t *testing.T, method, path, sessionID string, body any, ip string) apiResponse {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, testHTTP.URL+"/"+strings.TrimPrefix(path, "/"), reader)
	if err != nil {
		t.Fatal(err)
	}
	if sessionID != "" {
		req.Header.Set("X-API-AUTH", sessionID)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if ip != "" {
		req.Header.Set("X-Real-IP", ip)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return apiResponse{Status: resp.StatusCode, Body: b, Headers: resp.Header}
}

func TestLoginRateLimit(t *testing.T) {
	resetDB(t)
	email := "ratelimit-user@localhost"
	createTestUser(t, email, false)

	for i := 0; i < 10; i++ {
		resp := apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
			"email": email, "password": fmt.Sprintf("wrong-password-%d", i),
		}, fmt.Sprintf("10.0.0.%d", i+1))
		expectStatus(t, resp, 403)
	}
	resp := apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
		"email": email, "password": "wrong-password-x",
	}, "10.0.0.90")
	expectStatus(t, resp, 429)
	if !strings.Contains(string(resp.Body), "Too many failed login attempts for this account") {
		t.Fatalf("body = %s", resp.Body)
	}
	resp = apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
		"email": email, "password": "password",
	}, "10.0.0.91")
	expectStatus(t, resp, 429)

	// Repeating the same rejected password counts once per window
	dedupeEmail := "ratelimit-dedupe@localhost"
	createTestUser(t, dedupeEmail, false)
	for i := 0; i < 10; i++ {
		resp = apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
			"email": dedupeEmail, "password": "same-wrong-password",
		}, fmt.Sprintf("10.0.1.%d", i+1))
		expectStatus(t, resp, 403)
	}
	resp = apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
		"email": dedupeEmail, "password": "password",
	}, "10.0.1.90")
	expectStatus(t, resp, 200)

	// A successful login resets the account failure count
	resetEmail := "ratelimit-reset@localhost"
	createTestUser(t, resetEmail, false)
	for i := 0; i < 5; i++ {
		resp = apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
			"email": resetEmail, "password": fmt.Sprintf("reset-wrong-%d", i),
		}, fmt.Sprintf("10.0.2.%d", i+1))
		expectStatus(t, resp, 403)
	}
	resp = apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
		"email": resetEmail, "password": "password",
	}, "10.0.2.50")
	expectStatus(t, resp, 200)
	for i := 0; i < 5; i++ {
		resp = apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
			"email": resetEmail, "password": fmt.Sprintf("reset-wrong-b-%d", i),
		}, fmt.Sprintf("10.0.2.%d", i+51))
		expectStatus(t, resp, 403)
	}
}

func TestLoginIPRateLimit(t *testing.T) {
	resetDB(t)
	email := "ip-limit@localhost"
	createTestUser(t, email, false)

	for i := 0; i < 10; i++ {
		resp := apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
			"email": email, "password": "password",
		}, "10.1.0.1")
		expectStatus(t, resp, 200)
	}
	resp := apiDoWithIP(t, "POST", "api/sessions", "", map[string]any{
		"email": email, "password": "password",
	}, "10.1.0.1")
	expectStatus(t, resp, 429)
	if !strings.Contains(string(resp.Body), "Too many login attempts. Please try again in") {
		t.Fatalf("body = %s", resp.Body)
	}
}

func TestLoginCodeRateLimit(t *testing.T) {
	resetDB(t)
	for i := 0; i < 10; i++ {
		resp := apiDoWithIP(t, "GET", "api/login_with_code/invalid-code", "", nil, "10.2.0.1")
		expectStatus(t, resp, 400)
	}
	resp := apiDoWithIP(t, "GET", "api/login_with_code/invalid-code", "", nil, "10.2.0.1")
	expectStatus(t, resp, 429)
	if !strings.Contains(string(resp.Body), "Too many login attempts. Please try again in") {
		t.Fatalf("body = %s", resp.Body)
	}

	// Global failure counter blocks once the hourly limit is reached
	l := newWindowLimiter(1000, 60*60*1000)
	for i := 0; i < 1000; i++ {
		if err := l.consume("all", "Too many invalid login codes", limitUnitMinutes); err != nil {
			t.Fatalf("consume %d: %v", i, err)
		}
	}
	if err := l.check("all", "Too many invalid login codes", limitUnitMinutes); err == nil {
		t.Fatal("expected check to fail at limit")
	} else if apperr.HTTPCode(err) != 429 || !strings.Contains(err.Error(), "Too many invalid login codes") {
		t.Fatalf("err = %v", err)
	}
}

func TestShareInvitationRateLimit(t *testing.T) {
	resetDB(t)
	owner, ownerSess := createTestUser(t, "invite-owner@localhost", false)
	folderID := "000000000000000000000000000000F1"
	resp := putItemContent(t, ownerSess.ID, folderID+".md", makeFolderSerialized(folderID, "", "Folder", ""))
	expectStatus(t, resp, 200)
	resp = postAPI(t, "api/shares", ownerSess.ID, map[string]any{"folder_id": folderID})
	expectStatus(t, resp, 200)
	shareID, _ := resp.Map(t)["id"].(string)
	if shareID == "" {
		t.Fatalf("no share id: %s", resp.Body)
	}

	for i := 0; i < 50; i++ {
		resp = postAPI(t, "api/shares/"+shareID+"/users", ownerSess.ID, map[string]any{"email": "nobody@localhost"})
		expectStatus(t, resp, 404)
	}
	resp = postAPI(t, "api/shares/"+shareID+"/users", ownerSess.ID, map[string]any{"email": "nobody@localhost"})
	expectStatus(t, resp, 429)
	if !strings.Contains(string(resp.Body), "Too many invitations") {
		t.Fatalf("body = %s", resp.Body)
	}
	resp = getAPI(t, "api/users/nobody@localhost/public_key", ownerSess.ID)
	expectStatus(t, resp, 429)
	if !strings.Contains(string(resp.Body), "Too many invitations") {
		t.Fatalf("body = %s", resp.Body)
	}

	other, otherSess := createTestUser(t, "invite-other@localhost", false)
	if other.ID == owner.ID {
		t.Fatal("test users must differ")
	}
	resp = getAPI(t, "api/users/nobody@localhost/public_key", otherSess.ID)
	expectStatus(t, resp, 200)
}

func TestEmailChangeRateLimit(t *testing.T) {
	resetDB(t)
	user, sess := createTestUser(t, "emailchange@localhost", false)

	for i := 0; i < 3; i++ {
		resp := patchAPI(t, "api/users/"+user.ID, sess.ID, map[string]any{
			"email": fmt.Sprintf("emailchange-%d@localhost", i), "current_password": "password",
		})
		expectStatus(t, resp, 200)
	}
	resp := patchAPI(t, "api/users/"+user.ID, sess.ID, map[string]any{
		"email": "emailchange-4@localhost", "current_password": "password",
	})
	expectStatus(t, resp, 429)
	if !strings.Contains(string(resp.Body), "Too many email changes") {
		t.Fatalf("body = %s", resp.Body)
	}
	var email string
	if err := testServer.DB.QueryRow("SELECT email FROM users WHERE id = ?", user.ID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	if email != "emailchange@localhost" {
		t.Fatalf("email changed to %s", email)
	}
	// The limiter applies before the password check
	resp = patchAPI(t, "api/users/"+user.ID, sess.ID, map[string]any{
		"email": "emailchange-5@localhost", "current_password": "wrong-password",
	})
	expectStatus(t, resp, 429)
}

func TestAccountFailureLimiterUnit(t *testing.T) {
	l := newAccountFailureLimiter(2, 3600*1000, "Too many failed login attempts for this account")
	calls := 0
	fail := func() error {
		calls++
		return apperr.Forbidden("Invalid email or password")
	}
	if err := l.run("User@Example.com", "pw1", fail); apperr.HTTPCode(err) != 403 {
		t.Fatalf("err = %v", err)
	}
	// Same rejected password counts once
	if err := l.run("user@example.com", "pw1", fail); apperr.HTTPCode(err) != 403 {
		t.Fatalf("err = %v", err)
	}
	if err := l.run("user@example.com", "pw2", fail); apperr.HTTPCode(err) != 403 {
		t.Fatalf("err = %v", err)
	}
	before := calls
	err := l.run("user@example.com", "pw3", fail)
	if apperr.HTTPCode(err) != 429 || !strings.Contains(err.Error(), "Please try again in") {
		t.Fatalf("err = %v", err)
	}
	if calls != before {
		t.Fatalf("attempt called while blocked")
	}

	reset := newAccountFailureLimiter(2, 3600*1000, "Too many failed login attempts for this account")
	if err := reset.run("reset@example.com", "pw1", fail); apperr.HTTPCode(err) != 403 {
		t.Fatalf("err = %v", err)
	}
	if err := reset.run("reset@example.com", "ok", func() error { return nil }); err != nil {
		t.Fatalf("success err = %v", err)
	}
	if err := reset.run("reset@example.com", "pw1", fail); apperr.HTTPCode(err) != 403 {
		t.Fatalf("after reset err = %v", err)
	}
	if err := reset.run("reset@example.com", "pw2", fail); apperr.HTTPCode(err) != 403 {
		t.Fatalf("after reset err = %v", err)
	}
	if err := reset.run("reset@example.com", "pw3", fail); apperr.HTTPCode(err) != 429 {
		t.Fatalf("after reset block err = %v", err)
	}
	// A non-credential error is not counted
	internal := newAccountFailureLimiter(1, 3600*1000, "Too many failed login attempts for this account")
	boom := func() error { return apperr.New(503, "Authentication service unavailable") }
	if err := internal.run("user@example.com", "pw1", boom); err == nil {
		t.Fatal("expected error")
	}
	if err := internal.run("user@example.com", "pw1", func() error { return nil }); err != nil {
		t.Fatalf("unexpected block: %v", err)
	}
}
