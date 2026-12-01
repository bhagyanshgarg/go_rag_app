package api

import "github.com/gin-gonic/gin"

func RegisterRoutes(r *gin.RouterGroup) {
	auth := r.Group("/auth")
	{
		auth.POST("/register", RegisterView)
		auth.POST("/login", LoginView)
	}
}
