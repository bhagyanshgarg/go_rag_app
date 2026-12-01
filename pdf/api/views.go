package api

import (
	"log"
	"net/http"
	"strconv"

	"go_rag_project/chatbot/services"
	"go_rag_project/config"
	"go_rag_project/pdf/models"
	pdfServices "go_rag_project/pdf/services"

	"github.com/gin-gonic/gin"
)

type ProcessInput struct {
	URLs []string `json:"urls" binding:"required,min=1"`
}

func ProcessView(c *gin.Context) {
	var input ProcessInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userID := c.GetUint("user_id")

	// Process in background
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("PDF processing panic recovered: %v", r)
			}
		}()
		pdfServices.ProcessMultiple(userID, input.URLs)
	}()

	c.JSON(http.StatusAccepted, gin.H{
		"message": "processing started",
		"count":   len(input.URLs),
	})
}

func ListDocumentsView(c *gin.Context) {
	userID := c.GetUint("user_id")

	var docs []models.Document
	config.DB.Where("user_id = ?", userID).Order("created_at desc").Find(&docs)

	c.JSON(http.StatusOK, gin.H{"documents": docs})
}

func DeleteDocumentView(c *gin.Context) {
	userID := c.GetUint("user_id")
	docID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid document id"})
		return
	}

	// Find the document (ensure it belongs to this user)
	var doc models.Document
	if err := config.DB.Where("id = ? AND user_id = ?", docID, userID).First(&doc).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "document not found"})
		return
	}

	// Delete chunks from Milvus (ignore error if Milvus is down — document still gets deleted from DB)
	if err := services.DeleteDocumentChunks(userID, uint(docID)); err != nil {
		log.Printf("Warning: failed to delete chunks from Milvus for doc %d: %v", docID, err)
	}

	// Delete from database
	config.DB.Delete(&doc)

	c.JSON(http.StatusOK, gin.H{"message": "document deleted"})
}

func RetryDocumentView(c *gin.Context) {
	userID := c.GetUint("user_id")
	docID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid document id"})
		return
	}

	// Find the document (ensure it belongs to this user and is in failed state)
	var doc models.Document
	if err := config.DB.Where("id = ? AND user_id = ?", docID, userID).First(&doc).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "document not found"})
		return
	}

	if doc.Status != "failed" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only failed documents can be retried"})
		return
	}

	// Reset status and retry in background
	config.DB.Model(&doc).Updates(map[string]interface{}{
		"status":      "processing",
		"error":       "",
		"chunk_count": 0,
	})

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("Retry processing panic recovered: %v", r)
			}
		}()
		pdfServices.ReprocessDocument(&doc)
	}()

	c.JSON(http.StatusAccepted, gin.H{"message": "retry started"})
}
