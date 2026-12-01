package routes

import (
	chatbotApi "go_rag_project/chatbot/api"
	"go_rag_project/middlewares"
	pdfApi "go_rag_project/pdf/api"
	userApi "go_rag_project/user/api"

	"github.com/gin-gonic/gin"
)

func SetupRoutes(r *gin.Engine) {
	r.Use(middlewares.LoggingMiddleware())

	v1 := r.Group("/api/v1")
	{
		// Public routes
		userApi.RegisterRoutes(v1)

		// Protected routes
		protected := v1.Group("/", middlewares.AuthMiddleware())
		pdfApi.RegisterRoutes(protected)
		chatbotApi.RegisterRoutes(protected)
	}
}
