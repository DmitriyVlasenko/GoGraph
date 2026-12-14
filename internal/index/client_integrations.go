package index

import (
	"go/ast"
	"go/types"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

func addObservabilityRules(add addClientRule) {
	const otel = "go.opentelemetry.io/otel"
	add("OpenTelemetry", otel, "-", "setup", "SetTracerProvider SetMeterProvider")
	add("OpenTelemetry", otel+"/trace "+otel+"/sdk/trace "+otel+"/internal/global", "Tracer tracer", "trace", "Start")
	add("OpenTelemetry", otel+"/trace "+otel+"/sdk/trace", "Span recordingSpan", "trace", "RecordError AddEvent")
	add("OpenTelemetry", otel+"/sdk/trace", "-", "setup", "NewTracerProvider")
	add("OpenTelemetry", otel+"/sdk/metric", "-", "setup", "NewMeterProvider NewPeriodicReader")
	add("OpenTelemetry", otel+"/sdk/log", "-", "setup", "NewLoggerProvider NewBatchProcessor NewSimpleProcessor")
	for _, exporter := range strings.Fields("otlptrace/otlptracegrpc otlptrace/otlptracehttp otlpmetric/otlpmetricgrpc otlpmetric/otlpmetrichttp otlplog/otlploggrpc otlplog/otlploghttp") {
		add("OpenTelemetry", otel+"/exporters/otlp/"+exporter, "-", "export", "New")
	}
	const sentry = "github.com/getsentry/sentry-go"
	add("Sentry", sentry, "-", "setup", "Init NewClient")
	add("Sentry", sentry, "- Client Hub", "report", "CaptureException CaptureMessage CaptureEvent Recover RecoverWithContext")
	add("Sentry", sentry, "-", "trace", "StartSpan StartTransaction")
	add("Sentry", sentry+"/http", "-", "instrument", "New")
	add("Sentry", "github.com/samber/slog-sentry github.com/samber/slog-sentry/v2", "Option", "instrument", "NewSentryHandler")
}

func addRPCRules(add addClientRule) {
	add("gRPC", grpcPackage, "-", "setup", "NewServer NewClient Dial DialContext")
	add("gRPC", grpcPackage, "Server ServiceRegistrar", "register", "RegisterService")
	add("gRPC", grpcPackage, "Server", "serve", "Serve ServeHTTP")
	add("gRPC", grpcPackage, "-", "invoke", "Invoke NewClientStream")
	add("gRPC", grpcPackage, "ClientConn ClientConnInterface", "invoke", "Invoke NewStream")
	add("ConnectRPC", connectPackage, "-", "setup", "NewClient")
	add("ConnectRPC", connectPackage, "-", "register", "NewUnaryHandler NewClientStreamHandler NewServerStreamHandler NewBidiStreamHandler")
	add("ConnectRPC", connectPackage, "Client", "invoke", "CallUnary CallClientStream CallServerStream CallBidiStream CallClientStreamSimple CallServerStreamSimple CallBidiStreamSimple")
}

func addObjectStorageRules(add addClientRule) {
	const s3 = "github.com/aws/aws-sdk-go-v2/service/s3"
	add("Amazon S3", s3, "-", "setup", "New NewFromConfig")
	add("Amazon S3", s3, "Client", "read", "GetObject HeadObject GetObjectAttributes ListObjects ListObjectsV2")
	add("Amazon S3", s3, "Client", "write", "PutObject CopyObject CreateMultipartUpload UploadPart CompleteMultipartUpload")
	add("Amazon S3", s3, "Client", "delete", "DeleteObject DeleteObjects")
	add("Amazon S3", "github.com/aws/aws-sdk-go-v2/feature/s3/manager", "Uploader", "write", "Upload")
	add("Amazon S3", "github.com/aws/aws-sdk-go-v2/feature/s3/manager", "Downloader", "read", "Download")

	const minio = "github.com/minio/minio-go/v7"
	add("MinIO", minio, "-", "setup", "New")
	add("MinIO", minio, "Client", "read", "GetObject FGetObject StatObject ListObjects")
	add("MinIO", minio, "Client", "write", "PutObject FPutObject CopyObject ComposeObject")
	add("MinIO", minio, "Client", "delete", "RemoveObject RemoveObjects")

	const gcs = "cloud.google.com/go/storage"
	add("Google Cloud Storage", gcs, "-", "setup", "NewClient NewGRPCClient")
	add("Google Cloud Storage", gcs, "BucketHandle", "read", "Objects")
	add("Google Cloud Storage", gcs, "ObjectHandle", "read", "NewReader NewRangeReader Attrs")
	add("Google Cloud Storage", gcs, "ObjectHandle", "write", "NewWriter Update")
	add("Google Cloud Storage", gcs, "Copier Composer", "write", "Run")
	add("Google Cloud Storage", gcs, "ObjectHandle", "delete", "Delete")

	const azure = "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	add("Azure Blob Storage", azure+" "+azure+"/blob", "-", "setup", "NewClient NewClientWithNoCredential NewClientWithSharedKeyCredential NewClientFromConnectionString")
	add("Azure Blob Storage", azure+" "+azure+"/blob", "Client", "read", "DownloadStream DownloadBuffer DownloadFile GetProperties NewListBlobsFlatPager")
	add("Azure Blob Storage", azure+" "+azure+"/blockblob "+azure+"/appendblob "+azure+"/pageblob", "Client", "write", "Upload UploadBuffer UploadFile UploadStream CommitBlockList AppendBlock UploadPages")
	add("Azure Blob Storage", azure+" "+azure+"/blob", "Client", "delete", "DeleteBlob Delete")
	add("Azure Blob Storage", azure+"/container", "Client", "read", "NewListBlobsFlatPager NewListBlobsHierarchyPager")
}

func addTaskRules(add addClientRule) {
	const temporal = "go.temporal.io/sdk"
	add("Temporal", temporal+"/client", "-", "setup", "Dial DialContext NewLazyClient NewClient")
	add("Temporal", temporal+"/client "+temporal+"/internal", "Client WorkflowClient", "start workflow", "ExecuteWorkflow SignalWithStartWorkflow")
	add("Temporal", temporal+"/client "+temporal+"/internal", "Client WorkflowClient", "signal workflow", "SignalWorkflow")
	add("Temporal", temporal+"/worker", "-", "setup", "New")
	add("Temporal", temporal+"/worker "+temporal+"/internal", "Worker Registry WorkflowRegistry ActivityRegistry AggregatedWorker", "register", "RegisterWorkflow RegisterWorkflowWithOptions RegisterActivity RegisterActivityWithOptions")
	add("Temporal", temporal+"/worker "+temporal+"/internal", "Worker AggregatedWorker", "run worker", "Run Start")
	add("Temporal", temporal+"/workflow "+temporal+"/internal", "-", "run activity", "ExecuteActivity ExecuteLocalActivity")

	const asynq = "github.com/hibiken/asynq"
	add("Asynq", asynq, "-", "setup", "NewClient NewServer NewScheduler NewServeMux")
	add("Asynq", asynq, "Client", "enqueue", "Enqueue EnqueueContext")
	add("Asynq", asynq, "ServeMux", "register", "Handle HandleFunc")
	add("Asynq", asynq, "Scheduler", "schedule", "Register")
	add("Asynq", asynq, "Server Scheduler", "run worker", "Run Start")

	const cron = "github.com/robfig/cron github.com/robfig/cron/v3"
	add("cron", cron, "-", "setup", "New")
	add("cron", cron, "Cron", "schedule", "AddFunc AddJob Schedule")
	add("cron", cron, "Cron", "run scheduler", "Run Start")
}

func (b *builder) integrationHandler(info *types.Info, fn string, args []ast.Expr, op clientOperation) graph.NodeID {
	index := -1
	switch op.product {
	case "ConnectRPC":
		if op.action == "register" {
			index = 1
		}
	case "Temporal":
		switch op.action {
		case "register":
			index = 0
		case "run activity":
			index = 1
		case "start workflow":
			index = 2
			if fn == "SignalWithStartWorkflow" {
				index = 5
			}
		}
	case "Asynq":
		if op.action == "register" {
			index = 1
		}
	case "cron":
		if op.action == "schedule" {
			index = 1
		}
	}
	if index < 0 || index >= len(args) {
		return 0
	}
	return b.routeHandler(info, args[index])
}

func addSearchRules(add addClientRule) {
	const elastic = "github.com/elastic/go-elasticsearch"
	for _, version := range []string{"/v7", "/v8", "/v9"} {
		pkg := elastic + version
		add("Elasticsearch", pkg, "-", "setup", "NewClient NewDefaultClient NewTypedClient")
		add("Elasticsearch", pkg+"/esapi", "SearchRequest CountRequest GetRequest", "query", "Do")
		add("Elasticsearch", pkg+"/esapi", "IndexRequest CreateRequest UpdateRequest BulkRequest", "index", "Do")
		add("Elasticsearch", pkg+"/esapi", "DeleteRequest DeleteByQueryRequest", "delete", "Do")
		for _, endpoint := range []struct{ name, receiver, action string }{
			{"search", "Search", "query"}, {"msearch", "Msearch", "query"},
			{"get", "Get", "query"}, {"count", "Count", "query"},
			{"index", "Index", "index"}, {"create", "Create", "index"},
			{"update", "Update", "index"}, {"bulk", "Bulk", "index"},
			{"delete", "Delete", "delete"}, {"deletebyquery", "DeleteByQuery", "delete"},
		} {
			add("Elasticsearch", pkg+"/typedapi/core/"+endpoint.name, endpoint.receiver, endpoint.action, "Do")
		}
	}
	const openSearch = "github.com/opensearch-project/opensearch-go/v4"
	add("OpenSearch", openSearch+" "+openSearch+"/opensearchapi", "-", "setup", "NewClient NewDefaultClient")
	add("OpenSearch", openSearch+"/opensearchapi", "Client", "query", "Search MSearch MGet")
	add("OpenSearch", openSearch+"/opensearchapi", "documentClient", "query", "Get Source")
	add("OpenSearch", openSearch+"/opensearchapi", "Client", "index", "Index Update Bulk Reindex")
	add("OpenSearch", openSearch+"/opensearchapi", "documentClient", "index", "Create")
	add("OpenSearch", openSearch+"/opensearchapi", "documentClient", "delete", "Delete DeleteByQuery")
}

// Elasticsearch's low-level API exposes callable fields of named function
// types (such as esapi.Search), so the ordinary *types.Func lookup misses them.
func elasticFieldCall(info *types.Info, fun ast.Expr) (op clientOperation, api string, ok bool) {
	sel, ok := ast.Unparen(fun).(*ast.SelectorExpr)
	if !ok {
		return op, "", false
	}
	field, ok := info.Uses[sel.Sel].(*types.Var)
	if !ok || !field.IsField() || field.Pkg() == nil {
		return op, "", false
	}
	named, ok := types.Unalias(field.Type()).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return op, "", false
	}
	pkg := named.Obj().Pkg().Path()
	if field.Pkg().Path() != pkg {
		return op, "", false
	}
	switch pkg {
	case "github.com/elastic/go-elasticsearch/v7/esapi", "github.com/elastic/go-elasticsearch/v8/esapi", "github.com/elastic/go-elasticsearch/v9/esapi":
	default:
		return op, "", false
	}
	name := named.Obj().Name()
	switch name {
	case "Search", "Msearch", "Get", "Mget", "Count":
		op = clientOperation{"Elasticsearch", "query"}
	case "Index", "Create", "Update", "Bulk":
		op = clientOperation{"Elasticsearch", "index"}
	case "Delete", "DeleteByQuery":
		op = clientOperation{"Elasticsearch", "delete"}
	default:
		return op, "", false
	}
	return op, pkg + "." + name, true
}
