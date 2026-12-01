package api

import "github.com/gin-gonic/gin"

func RegisterRoutes(r *gin.RouterGroup) {
	chat := r.Group("/chat")
	{
		chat.POST("", ChatView)
		chat.GET("/sessions", ListSessionsView)
		chat.POST("/sessions", CreateSessionView)
		chat.DELETE("/sessions/:id", DeleteSessionView)
		chat.GET("/sessions/:id/messages", SessionMessagesView)
	}
}
