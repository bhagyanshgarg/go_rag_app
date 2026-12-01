package api

import (
	"net/http"
	"strconv"

	"go_rag_project/chatbot/services"

	"github.com/gin-gonic/gin"
)

type ChatInput struct {
	Question  string `json:"question" binding:"required"`
	SessionID uint   `json:"session_id" binding:"required"`
}

type CreateSessionInput struct {
	Title string `json:"title"`
}

func ChatView(c *gin.Context) {
	var input ChatInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userID := c.GetUint("user_id")
	answer, err := services.Chat(userID, input.SessionID, input.Question)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"answer": answer})
}

func ListSessionsView(c *gin.Context) {
	userID := c.GetUint("user_id")
	sessions, err := services.GetSessions(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"sessions": sessions})
}

func CreateSessionView(c *gin.Context) {
	var input CreateSessionInput
	c.ShouldBindJSON(&input) // title is optional

	userID := c.GetUint("user_id")
	session, err := services.CreateSession(userID, input.Title)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"session": session})
}

func DeleteSessionView(c *gin.Context) {
	userID := c.GetUint("user_id")
	sessionID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid session id"})
		return
	}

	if err := services.DeleteSession(userID, uint(sessionID)); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "session deleted"})
}

func SessionMessagesView(c *gin.Context) {
	userID := c.GetUint("user_id")
	sessionID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid session id"})
		return
	}

	messages, err := services.GetChatHistory(userID, uint(sessionID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"messages": messages})
}
