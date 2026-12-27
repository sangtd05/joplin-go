package api

import (
	"testing"
)

func TestLoginRateLimit(t *testing.T) {
	resetDB(t)
	email := "ratelimit-user@localhost"
	createTestUser(t, email, false)

	for i := 0; i < 10; i++ {
		resp := postAPI(t, "api/sessions", "", map[string]any{"email": email, "password": "wrong-password"})
		expectStatus(t, resp, 403)
	}
	resp := postAPI(t, "api/sessions", "", map[string]any{"email": email, "password": "wrong-password"})
	expectStatus(t, resp, 429)
	resp = postAPI(t, "api/sessions", "", map[string]any{"email": email, "password": "password"})
	expectStatus(t, resp, 429)

	other, _ := createTestUser(t, "other-user@localhost", false)
	resp = postAPI(t, "api/sessions", "", map[string]any{"email": other.Email, "password": "password"})
	expectStatus(t, resp, 200)
}
