package config

import (
	chatbotModels "go_rag_project/chatbot/models"
	pdfModels "go_rag_project/pdf/models"
	"go_rag_project/user/models"

	log "github.com/sirupsen/logrus"
)

// RunMigrations performs safe schema migration for all application models.
// It detects schema changes and prompts the user before applying them.
// Set AUTO_MIGRATE_CONFIRM=yes in the environment to skip the prompt (CI/CD).
func RunMigrations() {
	if err := SafeAutoMigrate(DB,
		&models.User{},
		&pdfModels.Document{},
		&chatbotModels.ChatSession{},
		&chatbotModels.ChatMessage{},
	); err != nil {
		log.Fatal("Migration failed: ", err)
	}
}
