package identity

import "github.com/gin-gonic/gin"

func RegisterRoutes(router *gin.Engine, svc *Service, memberWriteGuards ...gin.HandlerFunc) {
	if svc == nil {
		return
	}
	auth := router.Group("/v1/auth")
	auth.POST("/register", svc.registerHandler)
	auth.POST("/login", svc.loginHandler)
	auth.POST("/refresh", svc.refreshHandler)
	auth.POST("/logout", svc.logoutHandler)
	auth.POST("/otp/request", svc.otpRequestHandler)
	auth.POST("/password/reset", svc.passwordResetHandler)

	me := router.Group("/v1/me", svc.RequireAuth())
	me.GET("", svc.meHandler)
	me.POST("/password/change", svc.passwordChangeHandler)
	me.GET("/devices", svc.devicesHandler)
	me.DELETE("/devices/:device_id", svc.deleteDeviceHandler)
	me.POST("/switch-business", svc.switchBusinessHandler)

	businesses := router.Group("/v1/businesses/:business_id", svc.RequireAuth())
	members := []gin.HandlerFunc{svc.RequirePermission(PermissionMembershipWrite)}
	members = append(members, memberWriteGuards...)
	members = append(members, svc.addMemberHandler)
	businesses.POST("/members", members...)
}
