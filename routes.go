package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func setupRoutes(appServer *AppServer) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery(), errorHandlingMiddleware(), corsMiddleware())
	router.GET("/health", healthHandler)
	registerDesktopUIRoutes(router)
	router.OPTIONS("/api/v1/*path", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	api := router.Group("/api/v1", authMiddleware(appServer.authToken), crossOriginMiddleware())
	appServer.registerDesktopUpdateRoutes(api)
	api.GET("/settings", appServer.getSettingsHandler)
	api.PUT("/settings", appServer.putSettingsHandler)
	api.DELETE("/settings", appServer.deleteSettingsHandler)
	api.POST("/ai/models", appServer.aiModelsHandler)
	api.GET("/accounts", appServer.listAccountsHandler)
	api.POST("/accounts", appServer.createAccountHandler)
	api.PATCH("/accounts/:id", appServer.renameAccountHandler)
	api.DELETE("/accounts/:id", appServer.deleteAccountHandler)
	api.POST("/accounts/:id/reset-profile", appServer.resetAccountHandler)
	api.POST("/accounts/:id/review-publication", appServer.reviewPublicationHandler)
	api.GET("/overview", appServer.overviewHandler)
	api.GET("/overview/records/:kind/:id", appServer.overviewRecordHandler)
	// 旧任务仍可只读查询；只有调度器能创建发布任务。
	api.GET("/tasks", appServer.listPublishTasksHandler)
	api.GET("/tasks/:id", appServer.getPublishTaskHandler)
	api.GET("/schedules", appServer.listSchedulesHandler)
	api.POST("/schedules", appServer.createScheduleHandler)
	api.POST("/schedules/preview", appServer.previewScheduleHandler)
	api.POST("/schedules/next", appServer.nextScheduleHandler)
	api.GET("/schedules/:id", appServer.getScheduleHandler)
	api.PUT("/schedules/:id", appServer.updateScheduleHandler)
	api.DELETE("/schedules/:id", appServer.deleteScheduleHandler)
	api.GET("/schedules/:id/runs", appServer.listScheduleRunsHandler)
	api.POST("/schedules/:id/retry", appServer.retryScheduleHandler)
	api.Use(appServer.accountMiddleware())
	api.GET("/login/session", appServer.loginSessionHandler)
	api.GET("/account/verify", appServer.accountVerifyHandler)
	api.POST("/login/browser", appServer.openLoginBrowserHandler)
	api.DELETE("/login/browser", appServer.closeLoginBrowserHandler)
	api.DELETE("/login/cookies", appServer.deleteCookiesHandler)
	api.GET("/images/:id", appServer.getImageHandler)
	return router
}
