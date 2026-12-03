package chat

import (
	"context"
)

const titleMax = 30

type Titler interface {
	Title(ctx context.Context, prompt string) (string, error)
}
