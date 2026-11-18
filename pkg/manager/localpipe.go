package manager

import (
	"context"
	"io"

	"github.com/mae-cli/mae-core/pkg/task"
)

// Lets a local runner write to a TaskStream while consume reads from it as a recvStream.
type localPipe struct {
	ctx context.Context
	ch  chan *task.Chunk
	err error
}

func newLocalPipe(ctx context.Context) *localPipe {
	return &localPipe{ctx: ctx, ch: make(chan *task.Chunk, 64)}
}

func (p *localPipe) Context() context.Context { return p.ctx }

func (p *localPipe) Send(r *task.Chunk) error {
	select {
	case p.ch <- r:
		return nil
	case <-p.ctx.Done():
		return p.ctx.Err()
	}
}

func (p *localPipe) Recv() (*task.Chunk, error) {
	if r, ok := <-p.ch; ok {
		return r, nil
	}
	if p.err != nil {
		return nil, p.err
	}
	return nil, io.EOF
}
