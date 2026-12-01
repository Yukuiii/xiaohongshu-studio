package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *AppServer) openLoginBrowserHandler(c *gin.Context) {
	result, err := s.service(c).OpenLoginBrowser(c.Request.Context())
	if err != nil {
		respondError(c, http.StatusInternalServerError, "LOGIN_BROWSER_FAILED", "打开登录浏览器失败", err)
		return
	}
	respondSuccess(c, struct {
		*LoginBrowserResponse
		Mode string `json:"mode"`
	}{result, "native"}, "登录窗口已打开，请在本机完成扫码和账号验证")
}

func (s *AppServer) closeLoginBrowserHandler(c *gin.Context) {
	if r := requestAccount(c); r != nil {
		session := c.Query("session_id")
		r.mu.Lock()
		active := r.loginID
		r.mu.Unlock()
		if active != "" && session == "" {
			respondError(c, http.StatusBadRequest, "LOGIN_SESSION_REQUIRED", "请指定要结束的登录窗口", nil)
			return
		}
		if err := r.closeLogin(c.Request.Context(), session); err != nil {
			respondError(c, http.StatusInternalServerError, "LOGIN_CLOSE_FAILED", "结束登录窗口失败", err)
			return
		}
	} else {
		s.service(c).CloseLoginBrowser()
	}
	respondSuccess(c, gin.H{}, "登录窗口已结束，浏览器数据保留")
}
