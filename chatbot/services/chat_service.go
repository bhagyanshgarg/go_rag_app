package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"go_rag_project/chatbot/models"
	"go_rag_project/config"
)

// CreateSession creates a new chat session for the user
func CreateSession(userID uint, title string) (*models.ChatSession, error) {
	if title == "" {
		title = "New Chat"
	}
	session := models.ChatSession{
		UserID: userID,
		Title:  title,
	}
	if err := config.DB.Create(&session).Error; err != nil {
		return nil, err
	}
	return &session, nil
}

// GetSessions returns all chat sessions for a user (newest first)
func GetSessions(userID uint) ([]models.ChatSession, error) {
	var sessions []models.ChatSession
	err := config.DB.Where("user_id = ?", userID).Order("updated_at desc").Find(&sessions).Error
	return sessions, err
}

// DeleteSession deletes a session and all its messages
func DeleteSession(userID, sessionID uint) error {
	// Delete messages first
	if err := config.DB.Where("user_id = ? AND session_id = ?", userID, sessionID).Delete(&models.ChatMessage{}).Error; err != nil {
		return err
	}
	// Delete the session
	result := config.DB.Where("id = ? AND user_id = ?", sessionID, userID).Delete(&models.ChatSession{})
	if result.RowsAffected == 0 {
		return fmt.Errorf("session not found")
	}
	return result.Error
}

// Chat performs the RAG pipeline: embed query → search Milvus → call LLM (with conversation context)
func Chat(userID, sessionID uint, question string) (string, error) {
	// 1. Fetch recent conversation history for context (last 10 messages)
	var history []models.ChatMessage
	config.DB.Where("user_id = ? AND session_id = ?", userID, sessionID).
		Order("created_at desc").Limit(10).Find(&history)
	// Reverse to chronological order
	for i, j := 0, len(history)-1; i < j; i, j = i+1, j-1 {
		history[i], history[j] = history[j], history[i]
	}

	// 2. Embed the question
	queryEmbedding, err := GetEmbedding(question)
	if err != nil {
		return "", fmt.Errorf("embedding failed: %v", err)
	}

	// 3. Search for relevant chunks in Milvus (user-scoped)
	results, err := SearchChunks(userID, queryEmbedding, 5)
	if err != nil {
		return "", fmt.Errorf("search failed: %v", err)
	}

	// 4. Filter results by relevance score threshold
	const maxL2Distance = 1.0
	var relevantResults []SearchResult
	for _, r := range results {
		if r.Score <= maxL2Distance {
			relevantResults = append(relevantResults, r)
		}
	}

	if len(relevantResults) == 0 {
		noContextAnswer := "I don't have any relevant information in your uploaded documents to answer this question. Please upload documents that contain information about this topic, then ask again."
		msg := models.ChatMessage{
			UserID:    userID,
			SessionID: sessionID,
			Question:  question,
			Answer:    noContextAnswer,
		}
		config.DB.Create(&msg)
		updateSessionTitle(sessionID, question)
		return noContextAnswer, nil
	}

	// 5. Build context from retrieved chunks
	var contextParts []string
	for _, r := range relevantResults {
		contextParts = append(contextParts, r.Text)
	}
	docContext := strings.Join(contextParts, "\n\n---\n\n")

	// 6. Build conversation history string
	var conversationHistory string
	if len(history) > 0 {
		var historyParts []string
		for _, msg := range history {
			historyParts = append(historyParts, fmt.Sprintf("User: %s\nAssistant: %s", msg.Question, msg.Answer))
		}
		conversationHistory = strings.Join(historyParts, "\n\n")
	}

	// 7. Generate answer using LLM with document context + conversation history
	var prompt string
	if conversationHistory != "" {
		prompt = fmt.Sprintf(`You are a helpful assistant that answers questions based on the provided document context and conversation history.

IMPORTANT RULES:
- Use the document context below as your primary source of information.
- Use the conversation history to understand follow-up questions and maintain continuity.
- If the user asks about something from a previous message, refer to the conversation history.
- If neither the document context nor conversation history contains relevant information, say "I don't have relevant information to answer this question."
- Do NOT use your general knowledge. Do NOT make up information.
- Be concise and accurate.

Document context:
%s

Conversation history:
%s

Current question: %s

Answer:`, docContext, conversationHistory, question)
	} else {
		prompt = fmt.Sprintf(`You are a helpful assistant that ONLY answers questions based on the provided context from the user's documents.

IMPORTANT RULES:
- ONLY use information from the context below to answer the question.
- If the context does not contain relevant information to answer the question, say "I don't have relevant information in your documents to answer this question."
- Do NOT use your general knowledge. Do NOT make up information.
- Be concise and accurate.

Context from user's documents:
%s

Question: %s

Answer:`, docContext, question)
	}

	answer, err := callLLM(prompt)
	if err != nil {
		return "", fmt.Errorf("LLM failed: %v", err)
	}

	// 8. Save to chat history
	msg := models.ChatMessage{
		UserID:    userID,
		SessionID: sessionID,
		Question:  question,
		Answer:    answer,
	}
	config.DB.Create(&msg)
	updateSessionTitle(sessionID, question)

	return answer, nil
}

// updateSessionTitle sets the session title to the first question if it's still "New Chat"
func updateSessionTitle(sessionID uint, question string) {
	var session models.ChatSession
	if err := config.DB.First(&session, sessionID).Error; err != nil {
		return
	}
	if session.Title == "New Chat" {
		title := question
		if len(title) > 60 {
			title = title[:60] + "..."
		}
		config.DB.Model(&session).Update("title", title)
	}
	// Always update the updated_at timestamp
	config.DB.Model(&session).Update("updated_at", config.DB.NowFunc())
}

// GetChatHistory returns messages for a specific session
func GetChatHistory(userID, sessionID uint) ([]models.ChatMessage, error) {
	var messages []models.ChatMessage
	err := config.DB.Where("user_id = ? AND session_id = ?", userID, sessionID).Order("created_at asc").Find(&messages).Error
	return messages, err
}

func callLLM(prompt string) (string, error) {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}
	model := os.Getenv("LLM_MODEL")
	if model == "" {
		model = "llama3"
	}

	reqBody, _ := json.Marshal(map[string]interface{}{
		"model":  model,
		"prompt": prompt,
		"stream": false,
	})

	resp, err := http.Post(ollamaURL+"/api/generate", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return "", fmt.Errorf("ollama connection failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("ollama error (%d): %s", resp.StatusCode, string(body))
	}

	var result struct {
		Response string `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode error: %v", err)
	}

	return strings.TrimSpace(result.Response), nil
}
