# ==================== STAGE 1: Build ====================
FROM golang:1.26-alpine AS builder

# Install git (required for fetching Go modules from VCS)
RUN apk add --no-cache git

# Set the working directory inside the container
WORKDIR /app

# Copy go.mod and go.sum first (for better Docker layer caching)
COPY go.mod go.sum ./

# Download all Go module dependencies
RUN go mod download

# Copy the entire source code
COPY . .

# Build the Go binary with optimizations
# CGO_ENABLED=0 produces a statically-linked binary (no C dependencies)
# -ldflags="-s -w" strips debug info to reduce binary size
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /app/server .

# ==================== STAGE 2: Run ====================
FROM alpine:3.20

# Install ca-certificates (needed for HTTPS calls to external services)
RUN apk add --no-cache ca-certificates

# Create a non-root user for security
RUN adduser -D -h /app appuser

# Set working directory
WORKDIR /app

# Copy the compiled binary from the builder stage
COPY --from=builder /app/server .

# Copy static files (HTML frontend)
COPY --from=builder /app/static ./static

# Copy .env file (can be overridden at runtime with docker run --env-file)
COPY --from=builder /app/.env .

# Change ownership to non-root user
RUN chown -R appuser:appuser /app

# Switch to non-root user
USER appuser

# Expose the application port
EXPOSE 8080

# Run the application
CMD ["./server"]
