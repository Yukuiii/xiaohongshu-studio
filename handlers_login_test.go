package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoginBrowserReturnsOnlyNativeSession(t *testing.T) {
	manager := testAccountManager(t)
	a := manager.store.List()[0]
	r, err := manager.runtime(a.ID)
	require.NoError(t, err)
	session := "11111111111111111111111111111111"
	r.loginID = session
	r.service.logins.start(func() {}, time.Now().Add(time.Minute))
	t.Cleanup(r.service.logins.close)

	router := setupRoutes(NewAccountAppServer(manager, ""))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/login/browser", nil)
	request.Header.Set(accountHeader, a.ID)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Equal(t, "native", result.Data["mode"])
	require.Equal(t, a.ID, result.Data["account_id"])
	require.Equal(t, session, result.Data["session_id"])
	require.NotContains(t, result.Data, "desktop_url")
	require.Empty(t, response.Result().Cookies())
}

func TestCloseLoginBrowserRequiresCurrentSession(t *testing.T) {
	manager := testAccountManager(t)
	a := manager.store.List()[0]
	r, err := manager.runtime(a.ID)
	require.NoError(t, err)
	r.loginID = "11111111111111111111111111111111"
	router := setupRoutes(NewAccountAppServer(manager, ""))
	for _, test := range []struct {
		query  string
		status int
		code   string
	}{
		{"", http.StatusBadRequest, "LOGIN_SESSION_REQUIRED"},
		{"?session_id=old-session", http.StatusConflict, "LOGIN_SESSION_CHANGED"},
		{"?session_id=" + r.loginID, http.StatusOK, ""},
	} {
		t.Run(test.query, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodDelete, "/api/v1/login/browser"+test.query, nil)
			request.Header.Set(accountHeader, a.ID)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, test.status, response.Code, response.Body.String())
			if test.code != "" {
				var result ErrorResponse
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
				require.Equal(t, test.code, result.Code)
			}
			require.Empty(t, response.Result().Cookies())
		})
	}
}
