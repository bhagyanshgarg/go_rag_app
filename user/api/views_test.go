package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"go_rag_project/config"
	"go_rag_project/user/models"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func setupTestDB(t *testing.T) {
	os.Setenv("JWT_SECRET", "test_secret")
	dsn := "root:auriga123@tcp(localhost:3306)/go_rag_db?charset=utf8mb4&parseTime=True&loc=Local"
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal("failed to connect to test db:", err)
	}
	config.DB = db
	config.DB.AutoMigrate(&models.User{})
	// Clean up test users
	config.DB.Where("username LIKE ?", "testuser_%").Delete(&models.User{})
}

func setupRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	v1 := r.Group("/api/v1")
	RegisterRoutes(v1)
	return r
}

func TestRegister_Success(t *testing.T) {
	setupTestDB(t)
	r := setupRouter()

	body, _ := json.Marshal(AuthInput{Username: "testuser_1", Password: "password123"})
	req, _ := http.NewRequest("POST", "/api/v1/auth/register", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)
	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	assert.Equal(t, "registered successfully", resp["message"])

	// Cleanup
	config.DB.Where("username = ?", "testuser_1").Delete(&models.User{})
}

func TestRegister_DuplicateUser(t *testing.T) {
	setupTestDB(t)
	r := setupRouter()

	body, _ := json.Marshal(AuthInput{Username: "testuser_2", Password: "password123"})

	// First registration
	req, _ := http.NewRequest("POST", "/api/v1/auth/register", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)

	// Duplicate registration
	req, _ = http.NewRequest("POST", "/api/v1/auth/register", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusConflict, w.Code)

	// Cleanup
	config.DB.Where("username = ?", "testuser_2").Delete(&models.User{})
}

func TestRegister_InvalidInput(t *testing.T) {
	setupTestDB(t)
	r := setupRouter()

	body, _ := json.Marshal(map[string]string{"username": ""})
	req, _ := http.NewRequest("POST", "/api/v1/auth/register", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestLogin_Success(t *testing.T) {
	setupTestDB(t)
	r := setupRouter()

	// Register first
	body, _ := json.Marshal(AuthInput{Username: "testuser_3", Password: "password123"})
	req, _ := http.NewRequest("POST", "/api/v1/auth/register", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	// Login
	req, _ = http.NewRequest("POST", "/api/v1/auth/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	assert.NotEmpty(t, resp["token"])

	// Cleanup
	config.DB.Where("username = ?", "testuser_3").Delete(&models.User{})
}

func TestLogin_WrongPassword(t *testing.T) {
	setupTestDB(t)
	r := setupRouter()

	// Register
	body, _ := json.Marshal(AuthInput{Username: "testuser_4", Password: "password123"})
	req, _ := http.NewRequest("POST", "/api/v1/auth/register", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	// Login with wrong password
	body, _ = json.Marshal(AuthInput{Username: "testuser_4", Password: "wrongpass"})
	req, _ = http.NewRequest("POST", "/api/v1/auth/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)

	// Cleanup
	config.DB.Where("username = ?", "testuser_4").Delete(&models.User{})
}

func TestLogin_NonexistentUser(t *testing.T) {
	setupTestDB(t)
	r := setupRouter()

	body, _ := json.Marshal(AuthInput{Username: "nonexistent_user", Password: "password123"})
	req, _ := http.NewRequest("POST", "/api/v1/auth/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestPasswordIsHashed(t *testing.T) {
	setupTestDB(t)
	r := setupRouter()

	body, _ := json.Marshal(AuthInput{Username: "testuser_5", Password: "plaintext123"})
	req, _ := http.NewRequest("POST", "/api/v1/auth/register", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)

	// Verify password is NOT stored as plaintext
	var user models.User
	config.DB.Where("username = ?", "testuser_5").First(&user)
	assert.NotEqual(t, "plaintext123", user.Password)
	assert.Contains(t, user.Password, "$2a$") // bcrypt prefix

	// Cleanup
	config.DB.Where("username = ?", "testuser_5").Delete(&models.User{})
}
