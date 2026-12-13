package main

import (
	"net/http"
	"strings"

	gcs "cloud.google.com/go/storage"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/minio/minio-go/v7"
)

func objects(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := "fixture-private-object"
	aws := s3.New(s3.Options{})
	_, _ = aws.GetObject(ctx, &s3.GetObjectInput{Key: &key})
	_, _ = aws.PutObject(ctx, &s3.PutObjectInput{Key: &key})
	_, _ = aws.DeleteObject(ctx, &s3.DeleteObjectInput{Key: &key})
	minioClient, err := minio.New("localhost:9000", &minio.Options{})
	if err == nil {
		_, _ = minioClient.GetObject(ctx, "fixture", key, minio.GetObjectOptions{})
		_, _ = minioClient.PutObject(ctx, "fixture", key, strings.NewReader(""), 0, minio.PutObjectOptions{})
	}
	gcsClient, err := gcs.NewClient(ctx)
	if err == nil {
		object := gcsClient.Bucket("fixture").Object(key)
		_, _ = object.NewReader(ctx)
		_ = object.NewWriter(ctx).Close()
	}
	blobClient, err := azblob.NewClientWithNoCredential("https://example.invalid", nil)
	if err == nil {
		_, _ = blobClient.DownloadStream(ctx, "fixture", key, nil)
		_, _ = blobClient.UploadBuffer(ctx, "fixture", key, nil, nil)
	}
	w.WriteHeader(http.StatusNoContent)
}
