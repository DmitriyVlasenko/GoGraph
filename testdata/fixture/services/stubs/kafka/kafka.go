package kafka

type Writer struct{}

func (*Writer) WriteMessages(string) {}

type Reader struct{}

func (*Reader) ReadMessage()   {}
func NewReader(string) *Reader { return &Reader{} }
