package main

import (
	"context"

	"example.com/integrations/rpcfixture"
)

func main() {
	rpcfixture.CallWatch(context.Background(), nil)
}
