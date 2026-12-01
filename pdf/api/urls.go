package api

import "github.com/gin-gonic/gin"

func RegisterRoutes(r *gin.RouterGroup) {
	docs := r.Group("/documents")
	{
		docs.POST("/process", ProcessView)
		docs.GET("", ListDocumentsView)
		docs.DELETE("/:id", DeleteDocumentView)
		docs.POST("/:id/retry", RetryDocumentView)
	}
}
