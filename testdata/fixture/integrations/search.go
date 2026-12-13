package main

import (
	"net/http"

	"github.com/elastic/go-elasticsearch/v8/esapi"
	"github.com/opensearch-project/opensearch-go/v4/opensearchapi"
)

var elastic *esapi.API

func search(w http.ResponseWriter, r *http.Request) {
	_, _ = elastic.Search(elastic.Search.WithContext(r.Context()))
	client, err := opensearchapi.NewClient(opensearchapi.Config{})
	if err == nil {
		_, _ = client.Search(r.Context(), &opensearchapi.SearchReq{Indices: []string{"fixture-private-index"}})
	}
	w.WriteHeader(http.StatusNoContent)
}
