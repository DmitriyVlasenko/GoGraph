package main

import (
	"example.com/integrations/rpcfixture"
	"google.golang.org/grpc"
)

func main() {
	rpcfixture.RegisterShared(grpc.NewServer(), &rpcfixture.Alternative{})
}
