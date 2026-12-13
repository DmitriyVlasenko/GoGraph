package main

import "database/sql"

func init() { _, _ = sql.Open("clickhouse", "test-only") }
