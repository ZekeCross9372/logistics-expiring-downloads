package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/infrai-examples/logistics-expiring-downloads/internal/infrai"
)

func main() {
	bucket := flag.String("bucket", "private-logistics", "private storage bucket")
	key := flag.String("key", "manifests/example.pdf", "object key to download")
	expires := flag.Int("expires", 300, "link lifetime in seconds")
	filename := flag.String("filename", "manifest.pdf", "browser download filename")
	flag.Parse()

	client, err := infrai.New(os.Getenv("INFRAI_API_KEY"))
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := client.CreateBucket(ctx, *bucket); err != nil {
		log.Fatalf("create bucket: %v", err)
	}

	disposition := fmt.Sprintf(`attachment; filename="%s"`, *filename)
	idempotencyKey := requestID(*bucket, *key, *expires, disposition)
	download, err := client.PresignDownload(ctx, *bucket, *key, *expires, disposition, idempotencyKey)
	if err != nil {
		log.Fatalf("sign download: %v", err)
	}

	fmt.Printf("GET %s\n", download.URL)
}

func requestID(bucket, key string, expires int, disposition string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%s", bucket, key, expires, disposition)))
	return "logistics-download-" + hex.EncodeToString(sum[:12])
}
