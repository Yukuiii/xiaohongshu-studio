package main

import (
	"net/http"

	"github.com/Yukuiii/xiaohongshu-studio/cookies"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

// respondError 返回错误响应
func respondError(c *gin.Context, statusCode int, code, message string, details any) {
	if err, ok := details.(error); ok {
		if failure := accountFailure(err); failure != nil {
			statusCode, code, message, details = failure.Status, failure.Code, failure.Message, nil
		} else {
			details = err.Error()
		}
	}
	response := ErrorResponse{
		Error:   message,
		Code:    code,
		Details: details,
	}

	// 4xx 是调用方传错，5xx 才是服务端故障，用日志级别区分开。
	// 否则鉴权开启后被扫描器打，401 会把 ERROR 刷满。
	if statusCode < http.StatusInternalServerError {
		logrus.Warnf("%s %s %d", c.Request.Method, c.Request.URL.Path, statusCode)
	} else {
		logrus.Errorf("%s %s %d", c.Request.Method, c.Request.URL.Path, statusCode)
	}

	c.JSON(statusCode, response)
}

// respondSuccess 返回成功响应
func respondSuccess(c *gin.Context, data any, message string) {
	response := SuccessResponse{
		Success: true,
		Data:    data,
		Message: message,
	}

	logrus.Infof("%s %s %d", c.Request.Method, c.Request.URL.Path, http.StatusOK)

	c.JSON(http.StatusOK, response)
}

// loginSessionHandler 读取登录弹窗进度，不主动核验账号。
func (s *AppServer) loginSessionHandler(c *gin.Context) {
	status, err := s.service(c).LoginSessionStatus()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "STATUS_CHECK_FAILED",
			"读取登录会话失败", err)
		return
	}

	respondSuccess(c, status, "读取登录会话成功")
}

// accountVerifyHandler 手动核验账号登录态，并更新缓存。
func (s *AppServer) accountVerifyHandler(c *gin.Context) {
	status, err := s.service(c).VerifyLoginStatus(c.Request.Context())
	if err != nil {
		respondError(c, http.StatusInternalServerError, "STATUS_CHECK_FAILED",
			"检查登录状态失败", err)
		return
	}

	respondSuccess(c, status, "检查登录状态成功")
}

// deleteCookiesHandler 删除 cookies，重置登录状态
func (s *AppServer) deleteCookiesHandler(c *gin.Context) {
	err := s.service(c).DeleteCookies(c.Request.Context())
	if err != nil {
		respondError(c, http.StatusInternalServerError, "DELETE_COOKIES_FAILED",
			"删除 cookies 失败", err)
		return
	}

	if r := requestAccount(c); r != nil {
		respondSuccess(c, gin.H{"account_id": r.id}, "该账号的 Cookie 已清除，其他浏览器数据保留")
		return
	}
	cookiePath := cookies.GetCookiesFilePath()
	respondSuccess(c, map[string]interface{}{
		"cookie_path": cookiePath,
		"message":     "Cookies 已成功删除，登录状态已重置。下次操作时需要重新登录。",
	}, "删除 cookies 成功")
}

// healthHandler 健康检查
func healthHandler(c *gin.Context) {
	respondSuccess(c, map[string]any{
		"status":    "healthy",
		"service":   "xiaohongshu-studio",
		"version":   version,
		"timestamp": "now",
	}, "服务正常")
}
