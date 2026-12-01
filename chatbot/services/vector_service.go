package services

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/milvus-io/milvus-sdk-go/v2/client"
	"github.com/milvus-io/milvus-sdk-go/v2/entity"
	log "github.com/sirupsen/logrus"
)

const (
	collectionName = "rag_chunks"
	embeddingDim   = 768 // nomic-embed-text dimension
)

var milvusClient client.Client

func InitMilvus() error {
	addr := os.Getenv("MILVUS_ADDR")
	if addr == "" {
		addr = "localhost:19530"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, err := client.NewClient(ctx, client.Config{Address: addr})
	if err != nil {
		return fmt.Errorf("milvus connection failed: %v", err)
	}
	milvusClient = c

	if err := ensureCollection(context.Background()); err != nil {
		return err
	}
	log.Info("Milvus connected and collection ready")
	return nil
}

func ensureCollection(ctx context.Context) error {
	exists, err := milvusClient.HasCollection(ctx, collectionName)
	if err != nil {
		return err
	}
	if exists {
		return milvusClient.LoadCollection(ctx, collectionName, false)
	}

	schema := &entity.Schema{
		CollectionName: collectionName,
		Fields: []*entity.Field{
			{Name: "id", DataType: entity.FieldTypeVarChar, PrimaryKey: true, AutoID: false, TypeParams: map[string]string{"max_length": "64"}},
			{Name: "user_id", DataType: entity.FieldTypeInt64},
			{Name: "document_id", DataType: entity.FieldTypeInt64},
			{Name: "chunk_index", DataType: entity.FieldTypeInt64},
			{Name: "text", DataType: entity.FieldTypeVarChar, TypeParams: map[string]string{"max_length": "65535"}},
			{Name: "embedding", DataType: entity.FieldTypeFloatVector, TypeParams: map[string]string{"dim": fmt.Sprintf("%d", embeddingDim)}},
		},
	}

	if err := milvusClient.CreateCollection(ctx, schema, entity.DefaultShardNumber); err != nil {
		return fmt.Errorf("create collection failed: %v", err)
	}

	// Create index for vector search (FLAT for accuracy with small datasets)
	idx, _ := entity.NewIndexFlat(entity.L2)
	if err := milvusClient.CreateIndex(ctx, collectionName, "embedding", idx, false); err != nil {
		return fmt.Errorf("create index failed: %v", err)
	}

	// Create scalar index for user_id filtering
	milvusClient.CreateIndex(ctx, collectionName, "user_id", entity.NewScalarIndex(), false)

	return milvusClient.LoadCollection(ctx, collectionName, false)
}

type SearchResult struct {
	DocID      uint
	ChunkIndex int
	Text       string
	Score      float64
}

// StoreChunks stores text chunks with their embeddings in Milvus
func StoreChunks(userID, docID uint, chunks []string, embeddings [][]float64) error {
	ctx := context.Background()
	n := len(chunks)

	ids := make([]string, n)
	userIDs := make([]int64, n)
	docIDs := make([]int64, n)
	chunkIndices := make([]int64, n)
	texts := make([]string, n)
	vectors := make([][]float32, n)

	for i := range chunks {
		ids[i] = fmt.Sprintf("u%d_d%d_c%d", userID, docID, i)
		userIDs[i] = int64(userID)
		docIDs[i] = int64(docID)
		chunkIndices[i] = int64(i)
		texts[i] = chunks[i]
		if len(texts[i]) > 65535 {
			texts[i] = texts[i][:65535]
		}
		vectors[i] = make([]float32, len(embeddings[i]))
		for j, v := range embeddings[i] {
			vectors[i][j] = float32(v)
		}
	}

	columns := []entity.Column{
		entity.NewColumnVarChar("id", ids),
		entity.NewColumnInt64("user_id", userIDs),
		entity.NewColumnInt64("document_id", docIDs),
		entity.NewColumnInt64("chunk_index", chunkIndices),
		entity.NewColumnVarChar("text", texts),
		entity.NewColumnFloatVector("embedding", embeddingDim, vectors),
	}

	if _, err := milvusClient.Insert(ctx, collectionName, "", columns...); err != nil {
		return fmt.Errorf("milvus insert failed: %v", err)
	}

	milvusClient.Flush(ctx, collectionName, false)
	return nil
}

// SearchChunks queries Milvus for similar chunks filtered by user_id
func SearchChunks(userID uint, queryEmbedding []float64, topK int) ([]SearchResult, error) {
	ctx := context.Background()

	vector := make([]float32, len(queryEmbedding))
	for i, v := range queryEmbedding {
		vector[i] = float32(v)
	}

	sp, _ := entity.NewIndexFlatSearchParam()
	results, err := milvusClient.Search(
		ctx, collectionName, nil,
		fmt.Sprintf("user_id == %d", userID),
		[]string{"text", "document_id", "chunk_index"},
		[]entity.Vector{entity.FloatVector(vector)},
		"embedding", entity.L2, topK, sp,
	)
	if err != nil {
		return nil, fmt.Errorf("milvus search failed: %v", err)
	}

	var searchResults []SearchResult
	for _, result := range results {
		for i := 0; i < result.ResultCount; i++ {
			var text string
			var docID int64
			var chunkIdx int64

			if col, ok := result.Fields.GetColumn("text").(*entity.ColumnVarChar); ok {
				text, _ = col.ValueByIdx(i)
			}
			if col, ok := result.Fields.GetColumn("document_id").(*entity.ColumnInt64); ok {
				docID, _ = col.ValueByIdx(i)
			}
			if col, ok := result.Fields.GetColumn("chunk_index").(*entity.ColumnInt64); ok {
				chunkIdx, _ = col.ValueByIdx(i)
			}

			searchResults = append(searchResults, SearchResult{
				DocID:      uint(docID),
				ChunkIndex: int(chunkIdx),
				Text:       text,
				Score:      float64(result.Scores[i]),
			})
		}
	}
	return searchResults, nil
}

// DeleteDocumentChunks removes all chunks for a specific document
func DeleteDocumentChunks(userID, docID uint) error {
	ctx := context.Background()
	expr := fmt.Sprintf("user_id == %d && document_id == %d", userID, docID)
	return milvusClient.Delete(ctx, collectionName, "", expr)
}
