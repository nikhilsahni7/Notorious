package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"notorious-backend/internal/config"
	"notorious-backend/internal/services"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/joho/godotenv"
)

func main() {
	// Load environment variables
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, using system environment variables")
	}

	offset := flag.Int("resume", 0, "number of documents already ingested; skip this many")
	workersFlag := flag.Int("workers", 0, "explicit number of concurrent bulk workers (overrides INGEST_WORKERS / NumCPU*multiplier)")
	flag.Parse()

	// Load configuration
	cfg := config.Load()
	if *workersFlag > 0 {
		cfg.IngestWorkers = *workersFlag
	}

	// Initialize OpenSearch service
	openSearchService := services.NewOpenSearchService(cfg)
	openSearchService.SetYearSequenceOffset(*offset)

	// Get input path from command line argument
	args := flag.Args()
	if len(args) < 1 {
		log.Fatal("Usage: go run cmd/ingest/main.go [--resume=N] <path-to-json-file|s3://bucket/key|->")
	}
	inputPath := args[0]

	// Resolve input reader (local file, S3 object, or stdin)
	inputReader, err := resolveInput(inputPath, cfg)
	if err != nil {
		log.Fatalf("Error resolving input %s: %v", inputPath, err)
	}
	defer inputReader.Close()

	log.Printf("Starting ingestion of input: %s", inputPath)

	// Apply index template
	log.Println("Applying index template...")
	if err := openSearchService.ApplyIndexTemplate(); err != nil {
		log.Fatalf("Error applying index template: %v", err)
	}

	// Create index
	log.Println("Creating index...")
	if err := openSearchService.CreateIndex(); err != nil {
		log.Fatalf("Error creating index: %v", err)
	}

	// Process file
	if err := processFile(inputReader, *offset, cfg, openSearchService); err != nil {
		log.Fatalf("Error processing file: %v", err)
	}

	// Finalize index (enable replicas and refresh)
	log.Println("Finalizing index...")
	if err := openSearchService.FinalizeIndex(); err != nil {
		log.Fatalf("Error finalizing index: %v", err)
	}

	log.Println("Ingestion completed successfully!")
}

func processFile(input io.Reader, alreadyProcessed int, cfg *config.Config, openSearchService *services.OpenSearchService) error {
	reader := bufio.NewReaderSize(input, 4*1024*1024)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var totalProcessed int64
	var totalAcked int64
	startTime := time.Now()
	var skippedMalformed int64

	numWorkers := cfg.IngestWorkers
	if numWorkers <= 0 {
		numWorkers = runtime.NumCPU() * cfg.IngestWorkerMultiplier
	}
	if numWorkers < 1 {
		numWorkers = 1
	}
	batchSize := cfg.IngestBatchSize
	log.Printf("Ingest worker config: workers=%d batch_size=%d replicas=%d", numWorkers, batchSize, cfg.OpenSearchReplicas)

	const chunkSize = 2000
	chunkChan := make(chan [][]byte, numWorkers*4)
	doneChan := make(chan struct{}, numWorkers)
	firstErr := make(chan error, 1)

	skipUntil := alreadyProcessed
	if skipUntil > 0 {
		log.Printf("Skipping first %d previously ingested documents...", skipUntil)
	}

	for i := 0; i < numWorkers; i++ {
		workerID := i
		go func() {
			defer func() { doneChan <- struct{}{} }()

			batch := make([]services.Document, 0, batchSize)

			flush := func() bool {
				if len(batch) == 0 {
					return true
				}
				if err := openSearchService.BulkIndex(batch); err != nil {
					select {
					case firstErr <- fmt.Errorf("worker %d bulk index error: %w", workerID, err):
					default:
					}
					cancel()
					return false
				}
				atomic.AddInt64(&totalAcked, int64(len(batch)))
				batch = batch[:0]
				return true
			}

			for {
				select {
				case <-ctx.Done():
					return
				case rawChunk, ok := <-chunkChan:
					if !ok {
						flush()
						return
					}
					for _, rawBytes := range rawChunk {
						doc, err := openSearchService.TransformRawJSON(rawBytes)
						if err != nil {
							atomic.AddInt64(&skippedMalformed, 1)
							continue
						}
						batch = append(batch, doc)
						if len(batch) >= batchSize {
							if !flush() {
								return
							}
						}
					}
				}
			}
		}()
	}

	firstByte, err := peekFirstNonWhitespace(reader)
	if err != nil {
		close(chunkChan)
		for i := 0; i < numWorkers; i++ {
			<-doneChan
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("unable to inspect file format: %w", err)
	}
	if firstByte == '[' {
		_, _ = reader.ReadByte()
	}

	monitorTicker := time.NewTicker(30 * time.Second)
	defer monitorTicker.Stop()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-monitorTicker.C:
				processed := atomic.LoadInt64(&totalProcessed)
				acked := atomic.LoadInt64(&totalAcked)
				skipped := atomic.LoadInt64(&skippedMalformed)
				elapsed := time.Since(startTime)
				rate := float64(0)
				if elapsed.Seconds() > 0 {
					rate = float64(acked) / elapsed.Seconds()
				}
				log.Printf("[monitor] enqueued=%d acked=%d skipped=%d queue_chunks=%d elapsed=%s ack_rate=%.2f docs/sec",
					processed, acked, skipped, len(chunkChan), elapsed.Round(time.Second), rate)
			}
		}
	}()

	rawChunk := make([][]byte, 0, chunkSize)
	flushChunk := func() error {
		if len(rawChunk) == 0 {
			return nil
		}
		toSend := rawChunk
		rawChunk = make([][]byte, 0, chunkSize)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case chunkChan <- toSend:
			atomic.AddInt64(&totalProcessed, int64(len(toSend)))
			return nil
		}
	}

	readBuf := make([]byte, 4*1024*1024)
	objBuf := make([]byte, 0, 1024)
	var (
		depth    int
		inString bool
		escaped  bool
	)

scanLoop:
	for {
		if ctx.Err() != nil {
			break
		}
		n, rerr := reader.Read(readBuf)
		if n > 0 {
			data := readBuf[:n]
			for _, b := range data {
				if depth == 0 {
					if b == '{' {
						depth = 1
						objBuf = objBuf[:0]
						if skipUntil == 0 {
							objBuf = append(objBuf, b)
						}
					}
					continue
				}

				if skipUntil == 0 {
					objBuf = append(objBuf, b)
				}

				if inString {
					if escaped {
						escaped = false
					} else if b == '\\' {
						escaped = true
					} else if b == '"' {
						inString = false
					}
					continue
				}

				switch b {
				case '"':
					inString = true
				case '{':
					depth++
				case '}':
					depth--
					if depth == 0 {
						if skipUntil > 0 {
							skipUntil--
						} else {
							cp := make([]byte, len(objBuf))
							copy(cp, objBuf)
							rawChunk = append(rawChunk, cp)
							if len(rawChunk) >= chunkSize {
								if err := flushChunk(); err != nil {
									break scanLoop
								}
							}
						}
					}
				}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			close(chunkChan)
			for i := 0; i < numWorkers; i++ {
				<-doneChan
			}
			return fmt.Errorf("error reading input: %w", rerr)
		}
	}

	if ctx.Err() == nil {
		_ = flushChunk()
	}

	close(chunkChan)
	for i := 0; i < numWorkers; i++ {
		<-doneChan
	}

	select {
	case err := <-firstErr:
		if err != nil {
			return err
		}
	default:
	}

	totalTime := time.Since(startTime)
	finalTotal := atomic.LoadInt64(&totalProcessed)
	finalAcked := atomic.LoadInt64(&totalAcked)
	finalSkipped := atomic.LoadInt64(&skippedMalformed)
	rate := float64(0)
	if totalTime.Seconds() > 0 {
		rate = float64(finalAcked) / totalTime.Seconds()
	}

	log.Printf("Total documents processed: enqueued=%d acked=%d in %v (%.2f docs/sec)",
		finalTotal, finalAcked, totalTime, rate)
	if finalSkipped > 0 {
		log.Printf("Skipped %d malformed documents", finalSkipped)
	}

	return nil
}

func resolveInput(path string, cfg *config.Config) (io.ReadCloser, error) {
	if path == "-" {
		log.Println("Reading data from stdin")
		return io.NopCloser(os.Stdin), nil
	}

	if strings.HasPrefix(path, "s3://") {
		bucket, key, err := parseS3URI(path)
		if err != nil {
			return nil, err
		}

		s3Service, err := services.NewS3StreamService(cfg)
		if err != nil {
			return nil, fmt.Errorf("error creating S3 stream service: %w", err)
		}

		log.Printf("Streaming input from S3: s3://%s/%s", bucket, key)
		reader, err := s3Service.GetObject(context.Background(), bucket, key)
		if err != nil {
			return nil, err
		}
		return reader, nil
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("error opening file %s: %w", path, err)
	}
	log.Printf("Reading input from local file: %s", path)
	return file, nil
}

func parseS3URI(uri string) (string, string, error) {
	trimmed := strings.TrimPrefix(uri, "s3://")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid S3 URI: %s", uri)
	}
	return parts[0], parts[1], nil
}

func peekFirstNonWhitespace(r *bufio.Reader) (byte, error) {
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}

		// Handle UTF-8 BOM (0xEF 0xBB 0xBF)
		if b == 0xEF {
			next1, err := r.ReadByte()
			if err != nil {
				return 0, err
			}
			next2, err := r.ReadByte()
			if err != nil {
				return 0, err
			}

			if next1 == 0xBB && next2 == 0xBF {
				continue
			}

			if err := r.UnreadByte(); err != nil {
				return 0, err
			}
			if err := r.UnreadByte(); err != nil {
				return 0, err
			}
			if err := r.UnreadByte(); err != nil {
				return 0, err
			}
			return b, nil
		}

		if b == ' ' || b == '\n' || b == '\r' || b == '\t' {
			continue
		}
		if err := r.UnreadByte(); err != nil {
			return 0, err
		}
		return b, nil
	}
}

func streamBareObjects(ctx context.Context, r *bufio.Reader, emit func(map[string]interface{}) error, onMalformed func(error)) error {
	var (
		builder strings.Builder
		depth   int
		inObj   bool
	)

	flush := func() error {
		if builder.Len() == 0 {
			return nil
		}
		var rawDoc map[string]interface{}
		if err := json.Unmarshal([]byte(builder.String()), &rawDoc); err != nil {
			onMalformed(fmt.Errorf("error decoding JSON object: %w", err))
			return nil
		}
		if err := emit(rawDoc); err != nil {
			return err
		}
		builder.Reset()
		return nil
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		b, err := r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				if err := flush(); err != nil {
					return err
				}
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				return nil
			}
			return err
		}

		if b == '{' {
			depth++
			inObj = true
		}
		if inObj {
			builder.WriteByte(b)
		}
		if b == '}' {
			depth--
			if depth == 0 && inObj {
				if err := flush(); err != nil {
					return err
				}
				inObj = false
			}
		}
	}
}
