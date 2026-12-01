# Go RAG Project — Complete Documentation

A Retrieval-Augmented Generation (RAG) application built with Go. Upload PDFs, process them in parallel, and chat with an AI about the content.

---

## Table of Contents

1. [Project Overview](#project-overview)
2. [How RAG Works](#how-rag-works)
3. [Folder Structure](#folder-structure)
4. [Module-by-Module Breakdown](#module-by-module-breakdown)
5. [API Endpoints](#api-endpoints)
6. [How to Run](#how-to-run)
7. [Go Concepts Used](#go-concepts-used)

---

## Project Overview

This app lets users:
1. Register/Login (JWT authentication)
2. Submit URLs for processing — supports **PDFs, web pages, and text files** (parallel with goroutines)
3. Ask questions about their documents (AI answers using only their documents)

Each user only sees their own data — User A cannot access User B's documents or chat.

---

## How RAG Works

```
STEP 1 — INGEST (when user uploads a URL):
  URL → Download → Detect type (PDF/HTML/Text) → Extract text → Split into chunks → Generate embeddings → Store in Milvus

STEP 2 — QUERY (when user asks a question):
  Question → Generate embedding → Find similar chunks in Milvus → Send chunks + question to LLM → Return answer
```

**What is an embedding?**
- A list of numbers (vector) that represents the "meaning" of text
- Similar text → similar vectors → we can find relevant chunks by comparing vectors
- Example: "cat" and "kitten" would have similar embeddings

**What is a vector database (Milvus)?**
- A database optimized for storing and searching embeddings
- Given a question embedding, it finds the most similar stored chunks very quickly

---

## Folder Structure

```
go_rag_project/
├── main.go                          # App entry point
├── .env                             # Configuration (DB, ports, models)
├── docker-compose.yml               # Milvus setup
├── config/
│   └── database.go                  # MySQL connection
├── user/                            # 🔌 Auth module (reusable)
│   ├── api/
│   │   ├── urls.go                  # Route definitions
│   │   ├── views.go                 # HTTP handlers (controllers)
│   │   └── views_test.go           # Tests
│   ├── models/
│   │   └── user.go                  # User struct
│   └── services/
│       └── auth_service.go          # Business logic (register/login)
├── pdf/                             # 🔌 Document processing module (reusable)
│   ├── api/
│   │   ├── urls.go
│   │   └── views.go
│   ├── models/
│   │   └── document.go
│   └── services/
│       └── pdf_service.go           # Download, detect type, extract, chunk, parallel processing
├── chatbot/                         # 🔌 Chat/RAG module (reusable)
│   ├── api/
│   │   ├── urls.go
│   │   └── views.go
│   ├── models/
│   │   └── chat.go
│   └── services/
│       ├── chat_service.go          # RAG pipeline
│       ├── embedding_service.go     # Ollama embeddings
│       └── vector_service.go        # Milvus operations
├── basics/
│   └── utils/
│       └── utils.go                 # Generic utility functions
├── middlewares/
│   ├── auth.go                      # JWT validation
│   └── logging.go                   # Request logging
├── routes/
│   └── routes.go                    # Master router
└── static/
    └── index.html                   # Frontend UI
```

---

## Module-by-Module Breakdown

---

### 1. `main.go` — The Entry Point

```go
func main() {
    godotenv.Overload()                    // Load .env file into environment variables
    config.InitDB()                        // Connect to MySQL
    config.DB.AutoMigrate(...)             // Create/update database tables automatically
    chatbotServices.InitMilvus()           // Connect to Milvus vector DB
    
    r := gin.Default()                     // Create a Gin HTTP router
    r.Static("/static", "./static")        // Serve frontend files
    r.StaticFile("/", "./static/index.html")
    routes.SetupRoutes(r)                  // Register all API routes
    r.Run(":" + port)                      // Start the HTTP server
}
```

**Key Go concepts here:**
- `godotenv.Overload()` — reads `.env` file and sets environment variables (like DB password)
- `gin.Default()` — creates an HTTP server with logging and crash recovery built-in
- `AutoMigrate` — GORM looks at your struct fields and creates/updates the DB table columns to match

---

### 2. `config/database.go` — Database Connection

```go
var DB *gorm.DB    // Global variable accessible from any package via config.DB

func InitDB() {
    dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?...",
        os.Getenv("DB_USER"),       // Reads from .env
        os.Getenv("DB_PASSWORD"),
        os.Getenv("DB_HOST"),
        os.Getenv("DB_PORT"),
        os.Getenv("DB_NAME"),
    )
    db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
    DB = db
}
```

**What's happening:**
- `var DB *gorm.DB` — a package-level variable. Any file that imports `config` can use `config.DB`
- `gorm.Open(...)` — connects to MySQL and returns a DB handle
- DSN (Data Source Name) — the connection string format MySQL expects: `user:password@tcp(host:port)/dbname`

**Why GORM?**
- GORM is an ORM (Object-Relational Mapping) — it lets you interact with the database using Go structs instead of writing raw SQL
- `config.DB.Create(&user)` instead of `INSERT INTO users (...) VALUES (...)`
- `config.DB.Where("id = ?", 1).First(&user)` instead of `SELECT * FROM users WHERE id = 1`

---

### 3. `user/models/user.go` — The User Struct

```go
type User struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    Username  string    `gorm:"size:100;uniqueIndex;not null" json:"username"`
    Password  string    `gorm:"size:255;not null" json:"-"`
    CreatedAt time.Time `json:"created_at"`
}
```

**Understanding struct tags (the backtick parts):**

| Tag | Meaning |
|-----|---------|
| `gorm:"primaryKey"` | This is the table's primary key (auto-increment) |
| `gorm:"uniqueIndex"` | No two users can have the same username |
| `json:"id"` | When converted to JSON, this field appears as `"id"` |
| `json:"-"` | **Never** include this field in JSON responses (hides password) |

**Why `json:"-"` on Password?**
- When you return a user object in an API response, Go converts it to JSON
- Without `json:"-"`, the hashed password would be sent to the browser — a security risk

---

### 4. `user/services/auth_service.go` — Business Logic

```go
func validatePassword(password string) error {
    if len(password) < 8 {
        return fmt.Errorf("password must be at least 8 characters")
    }
    // Check for uppercase, lowercase, digit, special char...
}

func Register(username, password string) (*models.User, error) {
    if err := validatePassword(password); err != nil {
        return nil, err
    }
    
    // bcrypt.GenerateFromPassword — hashes the password
    // NEVER store plain text passwords in the database
    hashedPassword, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
    
    user := models.User{
        Username: username,
        Password: string(hashedPassword),    // Store the hash, not "password123"
    }
    config.DB.Create(&user)    // INSERT INTO users (username, password) VALUES (...)
    return &user, nil
}

func Login(username, password string) (string, error) {
    var user models.User
    config.DB.Where("username = ?", username).First(&user)    // Find user by username
    
    // Compare the provided password with the stored hash
    bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password))
    
    // Create a JWT token with user info inside it
    token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
        "user_id":  user.ID,
        "username": user.Username,
        "exp":      time.Now().Add(24 * time.Hour).Unix(),    // Expires in 24 hours
    })
    return token.SignedString([]byte(os.Getenv("JWT_SECRET")))
}
```

**Key concepts:**

**bcrypt** — A one-way hashing algorithm:
- `"password123"` → `"$2a$10$EkbnFiIgp..."` (you can't reverse this)
- On login, bcrypt compares the hash of the input with the stored hash
- Even if your database is stolen, attackers can't see the real passwords

**JWT (JSON Web Token)** — A signed token:
- Contains: `{user_id: 1, username: "bhagyansh", exp: ...}`
- Signed with a secret key — if anyone modifies it, the signature won't match
- Sent by the browser with every request: `Authorization: Bearer <token>`
- Server verifies the signature → trusts the user_id inside → no need to query DB every request

---

### 5. `user/api/views.go` — HTTP Handlers (Controllers)

```go
type AuthInput struct {
    Username string `json:"username" binding:"required"`
    Password string `json:"password" binding:"required"`
}

func RegisterView(c *gin.Context) {
    var input AuthInput
    
    // ShouldBindJSON reads the JSON request body into the struct
    // "binding:required" means it returns an error if the field is missing
    if err := c.ShouldBindJSON(&input); err != nil {
        c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
        return
    }
    
    user, err := services.Register(input.Username, input.Password)
    if err != nil {
        c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
        return
    }
    
    // gin.H{} is just a shortcut for map[string]interface{}{}
    c.JSON(http.StatusCreated, gin.H{"message": "registered successfully", "user_id": user.ID})
}
```

**What's `*gin.Context`?**
- It's the "everything about this request" object
- `c.ShouldBindJSON(&input)` — parse the request body
- `c.JSON(200, ...)` — send a JSON response
- `c.GetUint("user_id")` — get values set by middleware
- `c.GetHeader("Authorization")` — read request headers

**Pattern: Handler functions always follow this flow:**
1. Parse input (bind JSON)
2. Validate (binding tags or manual checks)
3. Call service (business logic)
4. Return response (JSON)

---

### 6. `user/api/urls.go` — Route Registration

```go
func RegisterRoutes(r *gin.RouterGroup) {
    auth := r.Group("/auth")        // Creates prefix: /api/v1/auth
    {
        auth.POST("/register", RegisterView)   // POST /api/v1/auth/register
        auth.POST("/login", LoginView)         // POST /api/v1/auth/login
    }
}
```

**Why this pattern?**
- Each module registers its own routes
- The main router passes a group, and the module attaches to it
- To reuse this module in another project: copy the `user/` folder, import it, call `RegisterRoutes`

---

### 7. `middlewares/auth.go` — JWT Authentication Middleware

```go
func AuthMiddleware() gin.HandlerFunc {
    return func(c *gin.Context) {
        // 1. Get the Authorization header
        authHeader := c.GetHeader("Authorization")    // "Bearer eyJhbG..."
        
        // 2. Extract the token (remove "Bearer " prefix)
        tokenString := strings.TrimPrefix(authHeader, "Bearer ")
        
        // 3. Parse and validate the token
        token, err := jwt.Parse(tokenString, func(t *jwt.Token) (interface{}, error) {
            return []byte(os.Getenv("JWT_SECRET")), nil    // The secret used to verify
        })
        
        if err != nil || !token.Valid {
            c.JSON(401, gin.H{"error": "invalid token"})
            c.Abort()    // STOP — don't call the next handler
            return
        }
        
        // 4. Extract user info and store it for the handler to use
        claims := token.Claims.(jwt.MapClaims)
        c.Set("user_id", uint(claims["user_id"].(float64)))
        c.Set("username", claims["username"].(string))
        
        c.Next()    // CONTINUE — call the next handler
    }
}
```

**What is middleware?**
- Code that runs BEFORE your handler
- Think of it as a "gatekeeper" — checks if the user is authenticated before letting them through
- `c.Abort()` — stops the request chain (user gets 401, handler never runs)
- `c.Next()` — passes control to the next handler in the chain
- `c.Set("user_id", ...)` — stores data that the handler can read with `c.GetUint("user_id")`

**Request flow with middleware:**
```
Request → LoggingMiddleware → AuthMiddleware → YourHandler → Response
                                    ↓ (if no token)
                              401 Unauthorized
```

---

### 8. `pdf/models/document.go` — Document Metadata

```go
type Document struct {
    ID         uint      `gorm:"primaryKey" json:"id"`
    UserID     uint      `gorm:"not null;index" json:"user_id"`
    Filename   string    `gorm:"size:255" json:"filename"`
    URL        string    `gorm:"type:text;not null" json:"url"`
    Status     string    `gorm:"size:20;default:pending" json:"status"`
    ChunkCount int       `gorm:"default:0" json:"chunk_count"`
    Error      string    `gorm:"type:text" json:"error,omitempty"`
    CreatedAt  time.Time `json:"created_at"`
}
```

**New tags explained:**
- `gorm:"index"` — creates a database index on `user_id` (makes WHERE queries faster)
- `gorm:"default:pending"` — if you don't set this field, it defaults to "pending"
- `json:"error,omitempty"` — don't include this field in JSON if it's empty

---

### 9. `pdf/services/pdf_service.go` — The Processing Pipeline

This is the most complex file. Let's break it down:

#### a) Supported Content Types

The processor auto-detects the URL content type and handles each differently:

| Type | Detection | Extraction Method |
|------|-----------|-------------------|
| PDF | File starts with `%PDF-` magic bytes | `ledongthuc/pdf` library (row-by-row text) |
| Web page | Content-Type contains `text/html` | `goquery` (strips scripts/styles/nav, extracts body text) |
| Plain text | Content-Type is `text/plain` | Used directly as-is |

```go
switch {
case len(data) >= 5 && string(data[:5]) == "%PDF-":
    text, err = ExtractText(data)              // PDF extraction
case strings.Contains(contentType, "html"):
    text, err = ExtractTextFromHTML(data)       // HTML → clean text
case strings.Contains(contentType, "text/plain"):
    text = string(data)                        // Direct text
default:
    // Try HTML first, fall back to plain text
    text, err = ExtractTextFromHTML(data)
}
```

#### b) HTML Text Extraction

```go
func ExtractTextFromHTML(data []byte) (string, error) {
    doc, _ := goquery.NewDocumentFromReader(bytes.NewReader(data))
    
    // Remove non-content elements
    doc.Find("script, style, nav, footer, header, aside").Remove()
    
    // Get clean text from body
    text := doc.Find("body").Text()
    // ... clean up whitespace ...
    return result, nil
}
```

**Why remove script/style/nav/footer?**
- `<script>` contains JavaScript code — not useful content
- `<style>` contains CSS — not useful content
- `<nav>`, `<footer>`, `<header>`, `<aside>` — typically navigation/boilerplate, not the main content

#### c) Parallel Processing with Goroutines

```go
func ProcessMultiple(userID uint, urls []string) []error {
    var wg sync.WaitGroup              // WaitGroup counts running goroutines
    errCh := make(chan error, len(urls))  // Channel to collect errors from goroutines

    for _, url := range urls {
        wg.Add(1)                      // Tell WaitGroup: "one more goroutine starting"
        go func(pdfURL string) {       // Launch a goroutine (lightweight thread)
            defer wg.Done()            // When done, tell WaitGroup: "one finished"
            if err := ProcessSingle(userID, pdfURL); err != nil {
                errCh <- err           // Send error into the channel
            }
        }(url)
    }

    wg.Wait()    // Block here until ALL goroutines call wg.Done()
    close(errCh) // Close the channel (no more errors coming)

    var errs []error
    for err := range errCh {    // Read all errors from the channel
        errs = append(errs, err)
    }
    return errs
}
```

**Goroutines explained:**
- `go func() { ... }()` — starts a function in a new goroutine (runs concurrently)
- If you have 3 PDFs, they all process at the same time (not one after another)
- `sync.WaitGroup` — a counter. Add(1) increments, Done() decrements, Wait() blocks until 0
- `chan error` — a channel (pipe) that goroutines use to send errors back to the main function

**Why `go func(pdfURL string)` and not `go func()`?**
- This is a Go gotcha! In a loop, `url` changes every iteration
- If you use `url` directly inside the goroutine, all goroutines might see the LAST value
- Passing it as a parameter (`pdfURL`) creates a copy for each goroutine

#### d) Download and Validate

```go
// No longer restricted to PDFs — downloads any URL
resp, err := http.Get(url)
data, _ := io.ReadAll(resp.Body)
contentType := resp.Header.Get("Content-Type")  // e.g., "text/html", "application/pdf"
// Then routes to the appropriate extractor based on content type
```

#### e) Extract Text from PDF

```go
func ExtractText(pdfData []byte) (string, error) {
    reader := bytes.NewReader(pdfData)
    pdfReader, _ := pdf.NewReader(reader, int64(len(pdfData)))
    
    var text strings.Builder    // Efficient string concatenation
    for i := 1; i <= pdfReader.NumPage(); i++ {
        page := pdfReader.Page(i)
        rows, _ := page.GetTextByRow()    // Get text organized by visual rows
        for _, row := range rows {
            for _, word := range row.Content {
                text.WriteString(word.S)
                text.WriteString(" ")
            }
            text.WriteString("\n")
        }
    }

    result := text.String()

    // Detect and fix character-spaced text
    if isCharSpaced(result) {
        result = fixCharSpacing(result)
    }

    return result, nil
}
```

**`strings.Builder` vs string concatenation:**
- `s += "word"` in a loop is slow (creates a new string every time)
- `strings.Builder` accumulates in a buffer and builds the final string once

**Character-spacing fix (`isCharSpaced` + `fixCharSpacing`):**
- Some PDF generators store text with spaces between every character
- This produces `"H T T P"` instead of `"HTTP"` which makes embeddings meaningless
- `isCharSpaced()` checks if >60% of characters are followed by a single space
- `fixCharSpacing()` collapses `"F i e l d i n g"` → `"Fielding"`
- Without this fix, vector search can never find relevant chunks because the embedding of
  `"H T T P i s a p r o t o c o l"` is completely different from `"HTTP is a protocol"`

#### f) Chunk Text with Overlap

```go
func ChunkText(text string, docID uint) []Chunk {
    words := strings.Fields(text)    // Split by whitespace into words
    
    for idx < len(words) {
        end := idx + ChunkSize       // Take 300 words
        chunkText := strings.Join(words[idx:end], " ")
        chunks = append(chunks, Chunk{...})
        idx += ChunkSize - ChunkOverlap    // Move forward by 270 (overlap of 30)
    }
    return chunks
}
```

**Why overlap?**
- Without overlap: chunk 1 ends at "The transformer uses", chunk 2 starts at "multi-head attention"
- With overlap: chunk 1 ends with "...uses multi-head attention", chunk 2 starts with "multi-head attention enables..."
- This prevents splitting a concept across chunk boundaries

---

### 10. `chatbot/services/embedding_service.go` — Ollama Embeddings

```go
func GetEmbedding(text string) ([]float64, error) {
    reqBody, _ := json.Marshal(embeddingRequest{
        Model: "nomic-embed-text",
        Input: text,
    })
    
    // Call Ollama's embedding API
    resp, _ := http.Post(ollamaURL+"/api/embed", "application/json", bytes.NewBuffer(reqBody))
    
    var result embeddingResponse
    json.NewDecoder(resp.Body).Decode(&result)
    
    return result.Embeddings[0], nil    // Returns []float64 with 768 numbers
}
```

**What this does:**
- Sends text to Ollama (a local AI model server)
- Gets back a vector of 768 numbers that represents the text's meaning
- "transformer architecture" → `[0.12, -0.34, 0.56, ...]` (768 numbers)

---

### 11. `chatbot/services/vector_service.go` — Milvus Operations

#### Storing chunks:
```go
func StoreChunks(userID, docID uint, chunks []string, embeddings [][]float64) error {
    // Prepare columns for Milvus (column-oriented storage)
    ids := []string{"u1_d5_c0", "u1_d5_c1", ...}
    userIDs := []int64{1, 1, 1, ...}
    vectors := [][]float32{...}    // The embedding vectors
    
    milvusClient.Insert(ctx, collectionName, "", columns...)
    milvusClient.Flush(ctx, collectionName, false)    // Persist to disk
}
```

#### Searching (with user isolation):
```go
func SearchChunks(userID uint, queryEmbedding []float64, topK int) ([]SearchResult, error) {
    // This is the KEY line — filter by user_id
    // User A's chunks are NEVER returned for User B's questions
    results, _ := milvusClient.Search(
        ctx, collectionName, nil,
        fmt.Sprintf("user_id == %d", userID),    // ← Data isolation filter
        []string{"text", "document_id"},
        []entity.Vector{entity.FloatVector(vector)},
        "embedding", entity.L2, topK, sp,
    )
    return results
}
```

**L2 distance:** Measures how "far apart" two vectors are. Smaller = more similar.

---

### 12. `chatbot/services/chat_service.go` — The RAG Pipeline

```go
func Chat(userID uint, question string) (string, error) {
    // STEP 1: Convert question to embedding
    queryEmbedding, _ := GetEmbedding(question)
    
    // STEP 2: Find similar chunks (only from THIS user's documents)
    results, _ := SearchChunks(userID, queryEmbedding, 2)
    
    // STEP 3: Build prompt with retrieved context
    context := join chunks into one string
    prompt := "Answer based on this context only.\n\nContext: " + context + "\n\nQuestion: " + question
    
    // STEP 4: Send to LLM for answer generation
    answer, _ := callLLM(prompt)
    
    // STEP 5: Save to history
    config.DB.Create(&ChatMessage{UserID: userID, Question: question, Answer: answer})
    
    return answer, nil
}
```

**This is RAG in action:**
- Without RAG: LLM answers from its training data (might hallucinate)
- With RAG: LLM answers ONLY from your specific documents (grounded, factual)

---

### 13. `routes/routes.go` — Master Router

```go
func SetupRoutes(r *gin.Engine) {
    r.Use(middlewares.LoggingMiddleware())    // Applied to ALL routes

    v1 := r.Group("/api/v1")                 // All routes start with /api/v1
    {
        // Public routes (no auth needed)
        userApi.RegisterRoutes(v1)           // /api/v1/auth/register, /api/v1/auth/login

        // Protected routes (JWT required)
        protected := v1.Group("/", middlewares.AuthMiddleware())
        pdfApi.RegisterRoutes(protected)     // /api/v1/documents/...
        chatbotApi.RegisterRoutes(protected) // /api/v1/chat/...
    }
}
```

**Route groups explained:**
- `r.Group("/api/v1")` — prefix for all child routes
- `v1.Group("/", middlewares.AuthMiddleware())` — all routes in this group require a valid JWT
- Public routes (login/register) are OUTSIDE the auth group — otherwise you couldn't log in!

---

### 14. `middlewares/logging.go` — Request Logger

```go
func LoggingMiddleware() gin.HandlerFunc {
    return func(c *gin.Context) {
        start := time.Now()
        c.Next()    // Let the handler run
        // After handler completes:
        log.WithFields(log.Fields{
            "method":   c.Request.Method,
            "path":     c.Request.URL.Path,
            "status":   c.Writer.Status(),
            "duration": time.Since(start),
        }).Info("request")
    }
}
```

**Note:** `c.Next()` calls the next handler. Code BEFORE `c.Next()` runs before the handler, code AFTER runs after.

---

## API Endpoints

| Method | Endpoint | Auth | Description |
|--------|----------|------|-------------|
| POST | `/api/v1/auth/register` | No | Register (requires strong password) |
| POST | `/api/v1/auth/login` | No | Login, returns JWT token |
| POST | `/api/v1/documents/process` | JWT | Submit URLs `{"urls": [...]}` (PDFs, web pages, text files) |
| GET | `/api/v1/documents` | JWT | List your documents + status |
| POST | `/api/v1/chat` | JWT | Ask question `{"question": "..."}` |
| GET | `/api/v1/chat/history` | JWT | Get conversation history |

---

## How to Run

### Prerequisites
```bash
# 1. MySQL running on port 3306
# 2. Ollama (AI models)
ollama serve
ollama pull nomic-embed-text    # For embeddings
ollama pull tinyllama           # For chat (lightweight)

# 3. Milvus (vector database)
sudo docker compose up -d
```

### Start the app
```bash
cd ~/go_rag_project
go run main.go
# Open http://localhost:8080
```

### Services

| Service | Port | What it does |
|---------|------|--------------|
| Go App | 8080 | Your backend + frontend |
| MySQL | 3306 | Users, documents, chat history |
| Milvus | 19530 | Vector embeddings storage + search |
| Ollama | 11434 | AI models (embeddings + LLM) |

---

## Go Concepts Used

### 1. Packages and Imports
```go
package services    // Every .go file declares its package
import "go_rag_project/config"    // Import by module path
```
- Files in the same folder must have the same package name
- Uppercase functions are exported (public): `func Register()` ✓
- Lowercase functions are private: `func validatePassword()` ✗ (only usable within the package)

### 2. Error Handling
```go
result, err := someFunction()
if err != nil {
    return nil, err    // Propagate the error up
}
```
- Go doesn't have exceptions — functions return errors explicitly
- Always check `err != nil` after calling functions that can fail

### 3. Pointers
```go
func Register(...) (*models.User, error)    // Returns a POINTER to User
```
- `*models.User` — a pointer (memory address) to a User struct
- `&user` — "give me the address of this variable"
- Why? Avoids copying large structs. Also allows returning `nil` (no user found)

### 4. Interfaces (implicit)
```go
// Gin's HandlerFunc is: type HandlerFunc func(*Context)
// Any function matching this signature IS a HandlerFunc — no explicit "implements" keyword
func LoginView(c *gin.Context) { ... }
```

### 5. Goroutines and Channels
```go
go func() { ... }()         // Start concurrent execution
ch := make(chan error, 10)   // Buffered channel (holds up to 10 errors)
ch <- err                    // Send into channel
err := <-ch                  // Receive from channel
```

### 6. Defer
```go
defer resp.Body.Close()    // Runs when function exits (cleanup)
defer wg.Done()            // Guaranteed to run even if panic occurs
```

### 7. Struct Tags
```go
type User struct {
    Name string `json:"name" gorm:"size:100" binding:"required"`
}
```
- These are metadata read by libraries at runtime using reflection
- `json` — how to serialize/deserialize JSON
- `gorm` — database column configuration
- `binding` — Gin validation rules

---

## Password Requirements

Registration requires:
- Minimum 8 characters
- At least 1 uppercase letter (A-Z)
- At least 1 lowercase letter (a-z)
- At least 1 digit (0-9)
- At least 1 special character (!@#$%...)

Example: `MyPass@123`

---

## Data Flow Diagram

```
Browser                    Go Server                 External Services
───────                    ─────────                 ─────────────────

[Login Form] ──POST────→ [AuthMiddleware] ──→ [LoginView]
                                                    │
                                              [auth_service.Login]
                                                    │
                                              bcrypt.Compare ←── MySQL (get user)
                                                    │
                                              jwt.Sign ──→ token
                                                    │
             ←── 200 {token} ─────────────────────────

[Upload PDFs] ──POST───→ [AuthMiddleware ✓] ──→ [ProcessView]
                                                    │
                                              go ProcessMultiple() ──→ (runs in background)
                                                    │
             ←── 202 "processing started" ──────────│
                                                    │
                                    ┌───────────────┼───────────────┐
                                    ↓               ↓               ↓
                              goroutine 1     goroutine 2     goroutine 3
                              DownloadPDF     DownloadPDF     DownloadPDF
                              ExtractText     ExtractText     ExtractText
                              ChunkText       ChunkText       ChunkText
                              GetEmbeddings   GetEmbeddings   GetEmbeddings ←── Ollama
                              StoreChunks     StoreChunks     StoreChunks   ←── Milvus
                                    │               │               │
                                    └───── wg.Wait() ───────────────┘
                                              Update status in MySQL

[Ask Question] ──POST──→ [AuthMiddleware ✓] ──→ [ChatView]
                                                    │
                                              [chat_service.Chat]
                                                    │
                                              GetEmbedding(question) ←── Ollama
                                                    │
                                              SearchChunks(user_id) ←── Milvus (filtered!)
                                                    │
                                              callLLM(context + question) ←── Ollama
                                                    │
                                              Save to chat_messages ←── MySQL
                                                    │
             ←── 200 {answer} ──────────────────────
```

---

## Recent Updates

---

### Safe Schema Migration (`config/migration.go` + `config/migrate.go`)

**Problem:** `AutoMigrate` runs every time the server starts. If someone accidentally changes a struct field (e.g., removes a column or changes a type), AutoMigrate blindly applies changes, potentially causing data loss.

**Solution:** `SafeAutoMigrate` — a wrapper that:
1. Compares current DB schema with struct definitions
2. Detects differences (new tables, new columns, type changes, orphan columns)
3. Prompts the user before applying changes
4. Silently migrates if nothing changed

#### How it works:

```go
// config/migrate.go — the public entry point
func RunMigrations() {
    if err := SafeAutoMigrate(DB,
        &models.User{},
        &pdfModels.Document{},
        &chatbotModels.ChatMessage{},
    ); err != nil {
        log.Fatal("Migration failed: ", err)
    }
}
```

```go
// config/migration.go — the detection logic
func SafeAutoMigrate(db *gorm.DB, models ...interface{}) error {
    // For each model:
    //   1. Check if table exists (NEW TABLE if not)
    //   2. Get existing columns from DB via migrator.ColumnTypes()
    //   3. Compare each struct field with DB column:
    //      - Missing in DB → NEW COLUMN
    //      - Base type mismatch → TYPE CHANGED
    //      - Exists in DB but not in struct → ORPHAN COLUMN
    //   4. If changes found → prompt user
    //   5. If no changes → migrate silently
}
```

**Type comparison logic:**
- MySQL's `ColumnTypes()` often returns just `"varchar"` without size
- `extractBaseType()` strips `(N)` suffixes before comparing: `varchar(100)` → `varchar`
- This prevents false positives on every server start

**Output when changes detected:**
```
┌──────────────────────────────────────────────────────────────────┐
│              ⚠️  SCHEMA CHANGES DETECTED                         │
├──────────────────────────────────────────────────────────────────┤
│  1. [NEW COLUMN    ] Table 'users': column 'email' (Go type: string) will be added
│  2. [ORPHAN COLUMN ] Table 'documents': column 'old_field' exists in DB but not in struct
├──────────────────────────────────────────────────────────────────┤
│  AutoMigrate will apply these changes to the database.           │
│  Note: AutoMigrate won't delete columns or reduce column sizes.  │
└──────────────────────────────────────────────────────────────────┘

Do you want to proceed with migration? (yes/no):
```

**CI/CD support:** Set `AUTO_MIGRATE_CONFIRM=yes` in environment to skip the prompt.

**Key Go concepts:**
- `gorm.Migrator` interface — introspects current DB state
- `gorm.Statement.Parse(model)` — extracts schema metadata from a struct
- `schema.Field` — contains `DBName`, `DataType`, `Size`, `TagSettings`, `FieldType`
- `bufio.NewReader(os.Stdin)` — reads user input from terminal

---

### Milvus Connection Timeout (`chatbot/services/vector_service.go`)

**Problem:** `client.NewClient()` used `context.Background()` (no timeout). If Milvus wasn't running, the server would hang forever at startup.

**Fix:** Added a 5-second timeout context:
```go
func InitMilvus() error {
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()

    c, err := client.NewClient(ctx, client.Config{Address: addr})
    // Now fails fast with an error instead of hanging
}
```

**Key Go concept:** `context.WithTimeout` — creates a context that automatically cancels after a duration. The Milvus SDK respects context cancellation and returns an error when time runs out.

---

### Relevance Filtering & Anti-Hallucination (`chatbot/services/chat_service.go`)

**Problem:** Milvus always returns the `topK` nearest vectors, regardless of how far away they are. If a user asks "tell me about 1971 India-Pakistan war" but has only uploaded a technical PDF, Milvus still returns chunks (just very dissimilar ones). The LLM then uses its general knowledge to hallucinate an answer.

**Fix (two layers):**

#### Layer 1 — L2 Distance Threshold:
```go
const maxL2Distance = 1.0

var relevantResults []SearchResult
for _, r := range results {
    if r.Score <= maxL2Distance {
        relevantResults = append(relevantResults, r)
    }
}

if len(relevantResults) == 0 {
    return "I don't have any relevant information in your uploaded documents...", nil
}
```

**What is L2 distance?**
- Euclidean distance between two vectors
- 0.0 = identical, higher = more different
- Threshold of 1.0 filters out chunks that are semantically unrelated to the query
- If ALL chunks score > 1.0, the chatbot refuses to answer rather than hallucinate

#### Layer 2 — Strict LLM System Prompt:
```go
prompt := `You are a helpful assistant that ONLY answers questions based on the provided context.

IMPORTANT RULES:
- ONLY use information from the context below to answer the question.
- If the context does not contain relevant information, say "I don't have relevant information..."
- Do NOT use your general knowledge. Do NOT make up information.
- Be concise and accurate.

Context from user's documents:
%s

Question: %s`
```

**Why both layers?**
- Layer 1 catches obvious mismatches (no relevant docs at all)
- Layer 2 catches subtle cases where chunks are somewhat related but don't actually answer the question

---

### Frontend Revamp (`static/index.html`)

**Old UI:** Single-page with inline CSS, cramped layout, no framework.

**New UI:** Built with **Tailwind CSS** (utility-first CSS framework via CDN) + **Alpine.js** (lightweight reactive framework):

#### Architecture:
```
Tailwind CSS (CDN) — Styling via utility classes (no custom CSS needed)
Alpine.js (CDN)   — Reactive state management (like mini-Vue.js)
```

#### Features:
- **Tab-based navigation** — Files and Chat are separate views
- **Card components** — each section is a bordered, rounded card with an icon
- **Professional dark theme** — consistent color system via Tailwind config
- **Responsive design** — works on mobile and desktop
- **Loading states** — spinners, disabled buttons during async operations
- **Chat UI** — message bubbles (user right, AI left), typing indicator with bouncing dots
- **Empty states** — helpful guidance when no documents or messages exist
- **Status badges** — colored pills for document status (pending/completed/failed)

#### Alpine.js pattern:
```html
<body x-data="app()">  <!-- All state lives in the app() function -->
    <div x-show="!authenticated">  <!-- Login screen -->
    <div x-show="authenticated">   <!-- Dashboard -->
        <button @click="activeTab = 'files'">  <!-- Tab switching -->
        <template x-for="doc in documents">    <!-- List rendering -->
        <input x-model="chatInput">            <!-- Two-way binding -->
```

#### Key fix — Duplicate chat bubble:
```html
<!-- AI Response (only shown when answer exists) -->
<div x-show="msg.answer" class="flex justify-start">
```
When user sends a message, we push `{question, answer: ''}` to show the user bubble immediately. The AI bubble only renders when `answer` is non-empty. The typing indicator shows separately via `x-show="chatLoading"`.

---

### Updated `main.go` — Clean Entry Point

```go
func main() {
    godotenv.Overload()

    config.InitDB()
    config.RunMigrations()    // ← All migration logic now in config package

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
```

**Why move migrations to config?**
- `main.go` should be a thin entry point — initialize and start
- Model imports (`user/models`, `pdf/models`, `chatbot/models`) are an internal concern of migration
- Adding new models means editing `config/migrate.go`, not `main.go`

---

### Updated Folder Structure

```
config/
├── database.go          # MySQL connection (InitDB)
├── migrate.go           # RunMigrations() — entry point for migrations
└── migration.go         # SafeAutoMigrate — schema detection + prompt logic
```

---

### Chat Sessions (`chatbot/models/chat.go`)

**Problem:** All messages were stored in a flat list per user with no way to organize separate conversations.

**Solution:** Added a `ChatSession` model and linked messages to sessions:

```go
type ChatSession struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    UserID    uint      `gorm:"not null;index" json:"user_id"`
    Title     string    `gorm:"size:255" json:"title"`
    CreatedAt time.Time `json:"created_at"`
    UpdatedAt time.Time `json:"updated_at"`
}

type ChatMessage struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    UserID    uint      `gorm:"not null;index" json:"user_id"`
    SessionID uint      `gorm:"not null;index" json:"session_id"`  // ← NEW
    Question  string    `gorm:"type:text;not null" json:"question"`
    Answer    string    `gorm:"type:text;not null" json:"answer"`
    CreatedAt time.Time `json:"created_at"`
}
```

**Session lifecycle:**
1. User clicks "New Chat" → `POST /chat/sessions` creates a session with title "New Chat"
2. User asks first question → title auto-updates to the first question (truncated to 60 chars)
3. All messages in the session are linked via `session_id`
4. `updated_at` timestamp updates on every new message (used for "most recent" sorting)

---

### Conversation Memory (`chatbot/services/chat_service.go`)

**Problem:** Each question was handled independently — the LLM had no knowledge of what was previously discussed in the session. Follow-up questions like "what was asked before?" would fail.

**Solution:** Fetch the last 10 messages from the session and include them in the LLM prompt:

```go
func Chat(userID, sessionID uint, question string) (string, error) {
    // 1. Fetch recent conversation history (last 10 messages)
    var history []models.ChatMessage
    config.DB.Where("user_id = ? AND session_id = ?", userID, sessionID).
        Order("created_at desc").Limit(10).Find(&history)
    // Reverse to chronological order
    for i, j := 0, len(history)-1; i < j; i, j = i+1, j-1 {
        history[i], history[j] = history[j], history[i]
    }

    // ... (embedding + Milvus search + filtering) ...

    // Build conversation history string
    var historyParts []string
    for _, msg := range history {
        historyParts = append(historyParts, fmt.Sprintf("User: %s\nAssistant: %s", msg.Question, msg.Answer))
    }
    conversationHistory := strings.Join(historyParts, "\n\n")

    // Include in prompt
    prompt := fmt.Sprintf(`...
Document context:
%s

Conversation history:
%s

Current question: %s

Answer:`, docContext, conversationHistory, question)
}
```

**How it works:**
- Fetches last 10 messages from the DB (ordered by `created_at desc`, then reversed)
- Formats them as `User: ...\nAssistant: ...` pairs
- LLM prompt now has TWO context sources: document chunks + conversation history
- This enables follow-up questions, references to earlier answers, and continuity

**Why limit to 10?**
- LLM context windows are finite
- More messages = longer prompt = slower response + higher chance of exceeding limits
- 10 messages covers most follow-up scenarios without bloating the prompt

---

### Document Management (`pdf/api/views.go`)

**New endpoints for file management:**

#### Delete Document — `DELETE /api/v1/documents/:id`
```go
func DeleteDocumentView(c *gin.Context) {
    // 1. Verify document belongs to the user
    // 2. Delete chunks from Milvus (vector DB)
    // 3. Delete record from MySQL
}
```
- Removes the document from both the relational DB and the vector store
- If Milvus is down, the document is still deleted from MySQL (graceful degradation)

#### Retry Failed Document — `POST /api/v1/documents/:id/retry`
```go
func RetryDocumentView(c *gin.Context) {
    // 1. Verify document belongs to user AND status is "failed"
    // 2. Reset status to "processing", clear error
    // 3. Reprocess in background goroutine
}
```
- Only works on documents with `status = "failed"`
- Uses `ReprocessDocument()` which re-downloads, re-extracts, re-chunks, and re-embeds
- Useful when temporary network issues caused the initial upload to fail

---

### Updated API Endpoints

| Method | Endpoint | Auth | Description |
|--------|----------|------|-------------|
| POST | `/api/v1/auth/register` | No | Register (requires strong password) |
| POST | `/api/v1/auth/login` | No | Login, returns JWT token |
| POST | `/api/v1/documents/process` | JWT | Submit URLs `{"urls": [...]}` |
| GET | `/api/v1/documents` | JWT | List your documents + status |
| DELETE | `/api/v1/documents/:id` | JWT | Delete a document + its chunks |
| POST | `/api/v1/documents/:id/retry` | JWT | Retry a failed document |
| POST | `/api/v1/chat` | JWT | Ask question `{"question": "...", "session_id": N}` |
| GET | `/api/v1/chat/sessions` | JWT | List all chat sessions |
| POST | `/api/v1/chat/sessions` | JWT | Create a new chat session |
| DELETE | `/api/v1/chat/sessions/:id` | JWT | Delete a session + its messages |
| GET | `/api/v1/chat/sessions/:id/messages` | JWT | Get messages for a session |

---

### Updated Frontend Features

#### Chat Tab:
- **Sessions sidebar** — lists all conversations, newest first
- **"New Chat" button** — creates a fresh session
- **Session selection** — click to load messages
- **Delete session** — hover to reveal trash icon, confirms before deleting
- **Conversation memory** — follow-up questions work because backend passes history to LLM

#### Files Tab:
- **Delete button** (🗑️) — on every document card, confirms before deleting
- **Retry button** (🔄) — appears only on failed documents, re-triggers processing
- **Status updates** — after retry, auto-refreshes document list after 3 seconds

---

### Updated Folder Structure

```
go_rag_project/
├── main.go                          # Thin entry point
├── config/
│   ├── database.go                  # MySQL connection
│   ├── migrate.go                   # RunMigrations() + model registration
│   └── migration.go                 # SafeAutoMigrate schema detection
├── chatbot/
│   ├── api/
│   │   ├── urls.go                  # Routes: POST /chat, GET/POST/DELETE /chat/sessions
│   │   └── views.go                 # Handlers: ChatView, ListSessionsView, etc.
│   ├── models/
│   │   └── chat.go                  # ChatSession + ChatMessage structs
│   └── services/
│       ├── chat_service.go          # RAG pipeline with conversation memory
│       ├── embedding_service.go     # Ollama embeddings
│       └── vector_service.go        # Milvus operations (with 5s timeout)
├── pdf/
│   ├── api/
│   │   ├── urls.go                  # Routes: POST /process, GET, DELETE /:id, POST /:id/retry
│   │   └── views.go                 # Handlers: ProcessView, DeleteDocumentView, RetryDocumentView
│   ├── models/
│   │   └── document.go
│   └── services/
│       └── pdf_service.go           # ProcessSingle + ReprocessDocument
├── user/                            # Auth module (unchanged)
├── middlewares/                      # JWT + logging (unchanged)
├── routes/
│   └── routes.go                    # Master router
└── static/
    └── index.html                   # Tailwind + Alpine.js frontend
```
