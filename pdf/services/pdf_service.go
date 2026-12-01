package services

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"time"
	"path"
	"strings"
	"sync"

	"go_rag_project/config"
	chatbotServices "go_rag_project/chatbot/services"
	"go_rag_project/pdf/models"

	"github.com/PuerkitoBio/goquery"
	"github.com/ledongthuc/pdf"
	log "github.com/sirupsen/logrus"
)

const (
	ChunkSize    = 300  // words per chunk
	ChunkOverlap = 30   // overlap words
	MaxChunks    = 200  // max chunks per document to prevent timeouts
)

type Chunk struct {
	DocID      uint
	ChunkIndex int
	Text       string
}

// ProcessMultiple processes multiple PDF URLs in parallel using goroutines
func ProcessMultiple(userID uint, urls []string) []error {
	var wg sync.WaitGroup
	errCh := make(chan error, len(urls))

	for _, url := range urls {
		wg.Add(1)
		go func(pdfURL string) {
			defer wg.Done()
			if err := ProcessSingle(userID, pdfURL); err != nil {
				errCh <- fmt.Errorf("%s: %v", pdfURL, err)
			}
		}(url)
	}

	wg.Wait()
	close(errCh)

	var errs []error
	for err := range errCh {
		errs = append(errs, err)
	}
	return errs
}

// ProcessSingle downloads, extracts, and chunks a single URL (PDF, webpage, or text)
func ProcessSingle(userID uint, url string) error {
	filename := path.Base(url)
	doc := models.Document{
		UserID:   userID,
		Filename: filename,
		URL:      url,
		Status:   "processing",
	}
	config.DB.Create(&doc)

	// Download content
	resp, err := fetchURL(url)
	if err != nil {
		doc.Status = "failed"
		doc.Error = fmt.Sprintf("download failed: %v", err)
		config.DB.Save(&doc)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		doc.Status = "failed"
		doc.Error = fmt.Sprintf("download failed: status %d", resp.StatusCode)
		config.DB.Save(&doc)
		return fmt.Errorf("status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		doc.Status = "failed"
		doc.Error = "failed to read response body"
		config.DB.Save(&doc)
		return err
	}

	// Detect content type and extract text accordingly
	contentType := resp.Header.Get("Content-Type")
	var text string

	switch {
	case len(data) >= 5 && string(data[:5]) == "%PDF-":
		text, err = ExtractText(data)
	case strings.Contains(contentType, "html"):
		text, err = ExtractTextFromHTML(data)
		if doc.Filename == "" || !strings.Contains(doc.Filename, ".") {
			doc.Filename = extractHTMLTitle(data, url)
		}
	case strings.Contains(contentType, "text/plain"):
		text = strings.TrimSpace(string(data))
		if text == "" {
			err = fmt.Errorf("empty text file")
		}
	default:
		// Try as HTML first, fall back to plain text
		text, err = ExtractTextFromHTML(data)
		if err != nil || len(strings.TrimSpace(text)) < 50 {
			text = strings.TrimSpace(string(data))
			if text == "" {
				err = fmt.Errorf("unsupported content type: %s", contentType)
			} else {
				err = nil
			}
		}
	}

	if err != nil {
		doc.Status = "failed"
		doc.Error = err.Error()
		config.DB.Save(&doc)
		return err
	}

	// Chunk text
	chunks := ChunkText(text, doc.ID)
	if len(chunks) > MaxChunks {
		chunks = chunks[:MaxChunks]
	}

	// Generate embeddings and store in vector DB
	chunkTexts := make([]string, len(chunks))
	for i, ch := range chunks {
		chunkTexts[i] = ch.Text
	}

	embeddings, err := chatbotServices.GetEmbeddings(chunkTexts)
	if err != nil {
		doc.Status = "failed"
		doc.Error = "embedding error: " + err.Error()
		config.DB.Save(&doc)
		return err
	}

	if err := chatbotServices.StoreChunks(userID, doc.ID, chunkTexts, embeddings); err != nil {
		doc.Status = "failed"
		doc.Error = "vector store error: " + err.Error()
		config.DB.Save(&doc)
		return err
	}

	doc.Status = "completed"
	doc.ChunkCount = len(chunks)
	config.DB.Save(&doc)

	log.Infof("Processed %s: %d chunks stored in vector DB", doc.Filename, len(chunks))
	return nil
}

// ExtractTextFromHTML extracts readable text from HTML content
func ExtractTextFromHTML(data []byte) (string, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("html parse error: %v", err)
	}

	// Remove script, style, nav, footer elements
	doc.Find("script, style, nav, footer, header, aside").Remove()

	// Extract text from body
	text := doc.Find("body").Text()
	// Clean up whitespace
	lines := strings.Split(text, "\n")
	var cleaned []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}

	result := strings.Join(cleaned, "\n")
	if len(result) < 50 {
		return "", fmt.Errorf("no meaningful text extracted from webpage")
	}
	return result, nil
}

func extractHTMLTitle(data []byte, fallbackURL string) string {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return fallbackURL
	}
	title := strings.TrimSpace(doc.Find("title").Text())
	if title != "" {
		return title
	}
	return fallbackURL
}

// DownloadPDF fetches a PDF from a URL
func DownloadPDF(url string) ([]byte, error) {
	resp, err := fetchURL(url)
	if err != nil {
		return nil, fmt.Errorf("download failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed: status %d", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType != "" && !strings.Contains(contentType, "pdf") && !strings.Contains(contentType, "octet-stream") {
		return nil, fmt.Errorf("not a PDF file (content-type: %s)", contentType)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("download read failed: %v", err)
	}

	if len(data) < 5 || string(data[:5]) != "%PDF-" {
		return nil, fmt.Errorf("not a valid PDF file")
	}

	return data, nil
}

// ExtractText extracts plain text from PDF bytes
func ExtractText(pdfData []byte) (string, error) {
	reader := bytes.NewReader(pdfData)
	pdfReader, err := pdf.NewReader(reader, int64(len(pdfData)))
	if err != nil {
		return "", fmt.Errorf("pdf parse error: %v", err)
	}

	var text strings.Builder
	for i := 1; i <= pdfReader.NumPage(); i++ {
		page := pdfReader.Page(i)
		if page.V.IsNull() {
			continue
		}

		// Try GetTextByRow first
		rows, err := page.GetTextByRow()
		if err != nil {
			continue
		}
		for _, row := range rows {
			for _, word := range row.Content {
				text.WriteString(word.S)
				text.WriteString(" ")
			}
			text.WriteString("\n")
		}
	}

	result := strings.TrimSpace(text.String())

	// Detect character-spaced text (e.g., "F i e l d i n g") and fix it
	if isCharSpaced(result) {
		result = fixCharSpacing(result)
	}

	if result == "" {
		return "", fmt.Errorf("no text extracted from PDF")
	}
	return result, nil
}

// isCharSpaced detects if text has spaces between every character
func isCharSpaced(text string) bool {
	// Check first 200 chars: if most single chars are followed by spaces, it's char-spaced
	sample := text
	if len(sample) > 200 {
		sample = sample[:200]
	}
	singleCharSpaces := 0
	total := 0
	for i := 0; i < len(sample)-2; i++ {
		if sample[i] != ' ' && sample[i] != '\n' {
			total++
			if sample[i+1] == ' ' && i+2 < len(sample) && sample[i+2] != ' ' && sample[i+2] != '\n' {
				singleCharSpaces++
			}
		}
	}
	if total == 0 {
		return false
	}
	return float64(singleCharSpaces)/float64(total) > 0.6
}

// fixCharSpacing removes spaces between individual characters
func fixCharSpacing(text string) string {
	lines := strings.Split(text, "\n")
	var fixed []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Remove single spaces between single characters
		var result strings.Builder
		runes := []rune(line)
		for i := 0; i < len(runes); i++ {
			if runes[i] == ' ' {
				// Check if it's a space between two single non-space chars
				if i > 0 && i < len(runes)-1 && runes[i-1] != ' ' && runes[i+1] != ' ' {
					// Check if next non-space is also followed by space (pattern: "a b c")
					if i+2 < len(runes) && runes[i+2] == ' ' {
						continue // Skip this space (char-spaced)
					}
					// Also skip if previous had same pattern
					if i >= 2 && runes[i-2] == ' ' {
						continue
					}
				}
			}
			result.WriteRune(runes[i])
		}
		fixed = append(fixed, result.String())
	}
	return strings.Join(fixed, "\n")
}

// ChunkText splits text into overlapping chunks by word count
func ChunkText(text string, docID uint) []Chunk {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}

	var chunks []Chunk
	idx := 0
	chunkIndex := 0

	for idx < len(words) {
		end := idx + ChunkSize
		if end > len(words) {
			end = len(words)
		}

		chunkText := strings.Join(words[idx:end], " ")
		chunks = append(chunks, Chunk{
			DocID:      docID,
			ChunkIndex: chunkIndex,
			Text:       chunkText,
		})

		chunkIndex++
		idx += ChunkSize - ChunkOverlap
	}

	return chunks
}

// ReprocessDocument retries processing an existing document record (used for retrying failed uploads)
func ReprocessDocument(doc *models.Document) {
	// Download content
	resp, err := fetchURL(doc.URL)
	if err != nil {
		doc.Status = "failed"
		doc.Error = fmt.Sprintf("download failed: %v", err)
		config.DB.Save(doc)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		doc.Status = "failed"
		doc.Error = fmt.Sprintf("download failed: status %d", resp.StatusCode)
		config.DB.Save(doc)
		return
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		doc.Status = "failed"
		doc.Error = "failed to read response body"
		config.DB.Save(doc)
		return
	}

	// Detect content type and extract text accordingly
	contentType := resp.Header.Get("Content-Type")
	var text string

	switch {
	case len(data) >= 5 && string(data[:5]) == "%PDF-":
		text, err = ExtractText(data)
	case strings.Contains(contentType, "html"):
		text, err = ExtractTextFromHTML(data)
		if doc.Filename == "" || !strings.Contains(doc.Filename, ".") {
			doc.Filename = extractHTMLTitle(data, doc.URL)
		}
	case strings.Contains(contentType, "text/plain"):
		text = strings.TrimSpace(string(data))
		if text == "" {
			err = fmt.Errorf("empty text file")
		}
	default:
		text, err = ExtractTextFromHTML(data)
		if err != nil || len(strings.TrimSpace(text)) < 50 {
			text = strings.TrimSpace(string(data))
			if text == "" {
				err = fmt.Errorf("unsupported content type: %s", contentType)
			} else {
				err = nil
			}
		}
	}

	if err != nil {
		doc.Status = "failed"
		doc.Error = err.Error()
		config.DB.Save(doc)
		return
	}

	// Chunk text
	chunks := ChunkText(text, doc.ID)
	if len(chunks) > MaxChunks {
		chunks = chunks[:MaxChunks]
	}

	// Generate embeddings and store in vector DB
	chunkTexts := make([]string, len(chunks))
	for i, ch := range chunks {
		chunkTexts[i] = ch.Text
	}

	embeddings, err := chatbotServices.GetEmbeddings(chunkTexts)
	if err != nil {
		doc.Status = "failed"
		doc.Error = "embedding error: " + err.Error()
		config.DB.Save(doc)
		return
	}

	if err := chatbotServices.StoreChunks(doc.UserID, doc.ID, chunkTexts, embeddings); err != nil {
		doc.Status = "failed"
		doc.Error = "vector store error: " + err.Error()
		config.DB.Save(doc)
		return
	}

	doc.Status = "completed"
	doc.ChunkCount = len(chunks)
	config.DB.Save(doc)

	log.Infof("Reprocessed %s: %d chunks stored in vector DB", doc.Filename, len(chunks))
}

// fetchURL performs a GET with a User-Agent and a timeout; many sites
// (e.g. Wikipedia) reject requests without a User-Agent with 403.
func fetchURL(url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; GoRAGBot/1.0)")
	client := &http.Client{Timeout: 60 * time.Second}
	return client.Do(req)
}
