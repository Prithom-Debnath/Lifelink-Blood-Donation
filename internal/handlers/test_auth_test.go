package handlers_test

import (
	"net/http"
	"testing"
	"time"

	"lifelink/internal/middleware"
)

const testJWTSecret = "lifelink-handler-test-secret"
const testUserID = "60d5ec49f1b24b2b8c8e1234"

func setTestAuthorization(t *testing.T, req *http.Request) {
	setTestAuthorizationAs(t, req, testUserID)
}

func setTestAuthorizationAs(t *testing.T, req *http.Request, userID string) {
	t.Helper()
	token, err := middleware.GenerateToken(userID, "test@example.com", testJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("failed to create test token: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
}
