package pgxpool

type Pool struct{}

func New(string) *Pool    { return &Pool{} }
func (*Pool) Exec(string) {}
