package dispatch

import (
	"context"
	"io"

	"github.com/mae-cli/mae-core/pkg/task"
)

// Lets a local runner write to a TaskStream while consume reads from it as a recvStream.
type localPipe struct {
	ctx context.Context
	Ch  chan *task.Chunk
	Err error
}

func NewLocalPipe(ctx context.Context) *localPipe {
	return &localPipe{ctx: ctx, Ch: make(chan *task.Chunk, 64)}
}

// Start runs fn in a goroutine and closes the stream when it returns.
func (p *localPipe) Start(fn func() error) {
	go func() {
		defer close(p.Ch)
		p.Err = fn()
	}()
}

func (p *localPipe) Context() context.Context { return p.ctx }

func (p *localPipe) Send(r *task.Chunk) error {
	select {
	case p.Ch <- r:
		return nil
	case <-p.ctx.Done():
		return p.ctx.Err()
	}
}

func (p *localPipe) Recv() (*task.Chunk, error) {
	if r, ok := <-p.Ch; ok {
		return r, nil
	}
	if p.Err != nil {
		return nil, p.Err
	}
	return nil, io.EOF
}
