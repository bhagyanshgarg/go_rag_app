package main

import (
	"os"

	chatbotServices "go_rag_project/chatbot/services"
	"go_rag_project/config"
	"go_rag_project/routes"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	log "github.com/sirupsen/logrus"
)

func main() {
	godotenv.Overload()

	config.InitDB()
	config.RunMigrations()

	if err := chatbotServices.InitMilvus(); err != nil {
		log.Warn("Milvus init failed (will retry on use): ", err)
	}

	r := gin.Default()
	r.Static("/static", "./static")
	r.StaticFile("/", "./static/index.html")

	routes.SetupRoutes(r)

	port := os.Getenv("SERVER_PORT")
	if port == "" {
		port = "8080"
	}

	log.Info("Server starting on port ", port)
	r.Run(":" + port)
}
