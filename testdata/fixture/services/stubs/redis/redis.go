// Package redis mimics promoted go-redis methods without opening sockets.
package redis

type cmdable struct{}

func (cmdable) Get(string)         {}
func (cmdable) Set(string, string) {}

type Client struct{ cmdable }

func NewClient(string) *Client { return &Client{} }

type Options struct{}

func (Options) Get(string) {}
