package index

import (
	"go/ast"
	"go/types"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// Client rules are keyed by the declaring import path, receiver and method.
// In particular, a promoted go-redis method belongs to cmdable. An unrelated
// Get method or a package alias named redis is insufficient evidence.
type clientOperation struct {
	product, action string
}

type addClientRule func(product, paths, receivers, action, names string)

var clients = clientRules()

func clientRules() map[string]map[string]clientOperation {
	rules := map[string]map[string]clientOperation{}
	add := func(product, paths, receivers, action, names string) {
		for _, pkg := range strings.Fields(paths) {
			if rules[pkg] == nil {
				rules[pkg] = map[string]clientOperation{}
			}
			for _, receiver := range strings.Fields(receivers) {
				for _, name := range strings.Fields(names) {
					if receiver != "-" {
						name = receiver + "." + name
					}
					rules[pkg][name] = clientOperation{product, action}
				}
			}
		}
	}
	const redis = "github.com/redis/go-redis/v9 github.com/go-redis/redis/v8 github.com/go-redis/redis/v7 github.com/go-redis/redis"
	const commands = "cmdable Cmdable Client ClusterClient UniversalClient Ring Pipeline Pipeliner Tx AutoPipeliner"
	add("Redis", redis, "-", "setup", "NewClient NewClusterClient NewFailoverClient NewFailoverClusterClient NewUniversalClient NewRing NewSentinelClient")
	add("Redis", redis, commands+" StringCmdable HashCmdable ListCmdable SetCmdable SortedSetCmdable GenericCmdable", "read", "Get MGet HGet HGetAll HMGet HExists Exists TTL LRange LLen SMembers SIsMember ZRange ZScore Scan Keys")
	add("Redis", redis, commands+" StringCmdable HashCmdable ListCmdable SetCmdable SortedSetCmdable GenericCmdable", "write", "Set SetEx SetNX MSet HSet HDel Del Unlink Expire Incr Decr IncrBy LPush RPush LPop RPop SAdd SRem ZAdd ZRem")
	add("Redis", redis, commands+" PubSubCmdable StreamCmdable", "publish", "Publish SPublish XAdd")
	add("Redis", redis, commands+" PubSub StreamCmdable", "consume", "Subscribe PSubscribe SSubscribe Receive ReceiveMessage XRead XReadGroup")
	add("Redis", redis, commands, "command", "Do Eval EvalSha Ping Pipelined TxPipelined")
	add("Redis", "github.com/gomodule/redigo/redis github.com/garyburd/redigo/redis", "-", "setup", "Dial DialURL DialContext DialURLContext")
	add("Redis", "github.com/gomodule/redigo/redis github.com/garyburd/redigo/redis", "Conn ConnWithContext", "command", "Do Send DoContext")

	const kafka = "github.com/segmentio/kafka-go"
	add("Kafka", kafka, "-", "setup", "NewReader NewWriter Dial DialContext DialLeader")
	add("Kafka", kafka, "Writer Conn Client", "publish", "WriteMessages WriteMessagesAt Write Produce")
	add("Kafka", kafka, "Reader Conn Client", "consume", "ReadMessage FetchMessage ReadBatch Read Fetch")
	const franz = "github.com/twmb/franz-go/pkg/kgo"
	add("Kafka", franz, "-", "setup", "NewClient")
	add("Kafka", franz, "Client", "publish", "Produce ProduceSync TryProduce")
	add("Kafka", franz, "Client", "consume", "PollFetches PollRecords")
	const sarama = "github.com/IBM/sarama github.com/Shopify/sarama"
	add("Kafka", sarama, "-", "setup", "NewClient NewConsumer NewConsumerGroup NewSyncProducer NewAsyncProducer NewSyncProducerFromClient NewAsyncProducerFromClient")
	add("Kafka", sarama, "SyncProducer syncProducer", "publish", "SendMessage SendMessages")
	add("Kafka", sarama, "ConsumerGroup consumerGroup Consumer consumer", "consume", "Consume ConsumePartition")
	const confluent = "github.com/confluentinc/confluent-kafka-go/v2/kafka github.com/confluentinc/confluent-kafka-go/kafka"
	add("Kafka", confluent, "-", "setup", "NewProducer NewConsumer")
	add("Kafka", confluent, "Producer", "publish", "Produce")
	add("Kafka", confluent, "Consumer", "consume", "Subscribe SubscribeTopics ReadMessage Poll")

	const pgx = "github.com/jackc/pgx/v5 github.com/jackc/pgx/v4 github.com/jackc/pgx"
	const pool = "github.com/jackc/pgx/v5/pgxpool github.com/jackc/pgx/v4/pgxpool"
	add("PostgreSQL", pgx+" "+pool, "-", "setup", "Connect ConnectConfig New NewWithConfig NewConnPool")
	add("PostgreSQL", pgx+" "+pool, "Conn Pool Tx dbTx ConnPool", "query", "Query QueryRow QueryFunc QueryEx QueryRowEx")
	add("PostgreSQL", pgx+" "+pool, "Conn Pool Tx dbTx ConnPool", "execute", "Exec ExecEx CopyFrom SendBatch")
	add("PostgreSQL", pgx+" "+pool, "Conn Pool Tx ConnPool", "session", "Begin BeginTx Ping Acquire")
	add("PostgreSQL", "github.com/lib/pq", "-", "setup", "NewConnector Open")
	add("PostgreSQL", "github.com/jackc/pgx/v5/stdlib github.com/jackc/pgx/v4/stdlib", "-", "setup", "OpenDB OpenDBFromPool")
	for pkg, product := range map[string]string{"postgres": "PostgreSQL", "mysql": "MySQL", "sqlite": "SQLite", "sqlserver": "SQL Server", "clickhouse": "ClickHouse"} {
		add(product, "gorm.io/driver/"+pkg, "-", "setup", "Open New")
	}
	add("MySQL", "github.com/go-sql-driver/mysql", "-", "setup", "NewConnector")
	add("ClickHouse", "github.com/ClickHouse/clickhouse-go/v2", "-", "setup", "Open OpenDB")
	const mongo = "go.mongodb.org/mongo-driver/mongo go.mongodb.org/mongo-driver/v2/mongo"
	add("MongoDB", mongo, "-", "setup", "Connect NewClient")
	add("MongoDB", mongo, "Collection Database", "query", "Find FindOne Aggregate CountDocuments Distinct RunCommand")
	add("MongoDB", mongo, "Collection", "write", "InsertOne InsertMany UpdateOne UpdateMany DeleteOne DeleteMany ReplaceOne BulkWrite FindOneAndUpdate FindOneAndDelete")
	const cassandra = "github.com/gocql/gocql github.com/apache/cassandra-gocql-driver/v2"
	add("Cassandra", cassandra, "-", "setup", "NewCluster NewSession")
	add("Cassandra", cassandra, "ClusterConfig", "setup", "CreateSession")
	add("Cassandra", cassandra, "Session", "query", "Query Bind")
	add("Cassandra", cassandra, "Session", "execute", "ExecuteBatch ExecuteBatchCAS MapExecuteBatchCAS")
	add("Cassandra", cassandra, "Query", "execute", "Exec Scan MapScan ScanCAS MapScanCAS Iter ExecContext ScanContext MapScanContext ScanCASContext MapScanCASContext IterContext")
	add("Cassandra", cassandra, "Batch", "execute", "Exec ExecCAS MapExecCAS Iter ExecContext ExecCASContext MapExecCASContext IterContext")
	const nats = "github.com/nats-io/nats.go"
	add("NATS", nats, "- Options", "setup", "Connect")
	add("NATS", nats, "Conn JetStream JetStreamContext js", "publish", "Publish PublishMsg PublishAsync PublishMsgAsync Request RequestMsg")
	add("NATS", nats, "Conn JetStream JetStreamContext js", "consume", "Subscribe SubscribeSync QueueSubscribe QueueSubscribeSync ChanSubscribe PullSubscribe")
	const amqp = "github.com/rabbitmq/amqp091-go github.com/streadway/amqp"
	add("AMQP", amqp, "-", "setup", "Dial DialConfig DialTLS")
	add("AMQP", amqp, "Channel", "publish", "Publish PublishWithContext")
	add("AMQP", amqp, "Channel", "consume", "Consume ConsumeWithContext Get")

	const prometheus = "github.com/prometheus/client_golang/prometheus"
	add("Prometheus", prometheus, "-", "setup", "NewRegistry NewPedanticRegistry NewCounter NewCounterVec NewGauge NewGaugeVec NewGaugeFunc NewHistogram NewHistogramVec NewSummary NewSummaryVec")
	add("Prometheus", prometheus, "- Registry Registerer wrappingRegisterer", "register", "Register MustRegister")
	add("Prometheus", prometheus, "Counter counter Gauge gauge", "record", "Add Inc Dec Sub Set SetToCurrentTime")
	add("Prometheus", prometheus, "Observer Histogram histogram Summary summary noObjectivesSummary", "record", "Observe")
	add("Prometheus", prometheus+"/promhttp", "-", "expose", "Handler HandlerFor HandlerForTransactional")
	add("Prometheus", prometheus+"/promhttp", "-", "instrument", "InstrumentMetricHandler InstrumentHandlerCounter InstrumentHandlerDuration InstrumentHandlerInFlight InstrumentHandlerRequestSize InstrumentHandlerResponseSize InstrumentHandlerTimeToWriteHeader InstrumentRoundTripperCounter InstrumentRoundTripperDuration InstrumentRoundTripperInFlight")
	add("Prometheus", "github.com/prometheus/client_golang/api", "-", "setup", "NewClient")
	add("Prometheus", "github.com/prometheus/client_golang/api/prometheus/v1", "API httpAPI", "query", "Query QueryRange QueryExemplars")

	add("slog", "log/slog", "-", "setup", "New SetDefault")
	add("slog", "log/slog", "- Logger", "log", "Debug Info Warn Error DebugContext InfoContext WarnContext ErrorContext Log LogAttrs")
	add("Zap", "go.uber.org/zap", "-", "setup", "New NewNop NewProduction NewDevelopment NewExample ReplaceGlobals")
	add("Zap", "go.uber.org/zap", "Config", "setup", "Build")
	add("Zap", "go.uber.org/zap", "Logger SugaredLogger", "log", "Debug Info Warn Error DPanic Panic Fatal Log")
	add("Zap", "go.uber.org/zap", "SugaredLogger", "log", "Debugf Infof Warnf Errorf DPanicf Panicf Fatalf Logf Debugw Infow Warnw Errorw DPanicw Panicw Fatalw Logw")
	add("Zap", "go.uber.org/zap/zapcore", "CheckedEntry", "log", "Write")
	add("Zerolog", "github.com/rs/zerolog", "-", "setup", "New")
	add("Zerolog", "github.com/rs/zerolog", "Event", "log", "Msg Msgf MsgFunc Send")
	add("Zerolog", "github.com/rs/zerolog", "Logger", "log", "Write")
	add("Logrus", "github.com/sirupsen/logrus", "-", "setup", "New")
	add("Logrus", "github.com/sirupsen/logrus", "- Logger Entry", "log", "Trace Debug Info Print Warn Warning Error Fatal Panic Log Tracef Debugf Infof Printf Warnf Warningf Errorf Fatalf Panicf Logf Traceln Debugln Infoln Println Warnln Warningln Errorln Fatalln Panicln Logln")
	addObservabilityRules(add)
	addRPCRules(add)
	addObjectStorageRules(add)
	addTaskRules(add)
	addSearchRules(add)
	return rules
}

func clientCall(fn *types.Func) (clientOperation, bool) {
	rules := clients[fn.Pkg().Path()]
	if rules == nil {
		return clientOperation{}, false
	}
	key := fn.Name()
	if recv := fn.Origin().Signature().Recv(); recv != nil {
		typ := types.Unalias(recv.Type())
		if p, ok := typ.(*types.Pointer); ok {
			typ = types.Unalias(p.Elem())
		}
		named, ok := typ.(*types.Named)
		if !ok {
			return clientOperation{}, false
		}
		key = named.Obj().Name() + "." + key
	}
	op, ok := rules[key]
	return op, ok
}

// kafka-go also supports constructing a writer without a constructor call.
func (b *builder) recordClientLiteral(w pending, lit *ast.CompositeLit) {
	if lit.Type == nil {
		return
	}
	typ := w.info.TypeOf(lit)
	if typ == nil {
		return
	}
	named, ok := types.Unalias(typ).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.Obj().Name() != "Writer" || named.Obj().Pkg().Path() != "github.com/segmentio/kafka-go" {
		return
	}
	line, _ := b.lines(lit.Pos(), lit.Pos())
	b.g.Sites = append(b.g.Sites, graph.Site{Kind: "client", Owner: w.owner, Line: line, Product: "Kafka", Action: "setup", API: "github.com/segmentio/kafka-go.Writer"})
}

func sqlProduct(driver string) string {
	switch strings.ToLower(driver) {
	case "postgres", "postgresql", "pgx", "pgx/v5", "pgx/v4":
		return "PostgreSQL"
	case "mysql":
		return "MySQL"
	case "sqlite", "sqlite3":
		return "SQLite"
	case "clickhouse":
		return "ClickHouse"
	case "sqlserver", "mssql":
		return "SQL Server"
	}
	return ""
}
