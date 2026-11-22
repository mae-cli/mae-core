// TODO: review
package chat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/manager"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/store"
	"github.com/mae-cli/mae-core/pkg/task"
)

// Used for persistence: the request ctx may be cancelled, and these
// writes must still land
var bg = context.Background()

type Service struct {
	Mgr       manager.ManagerService
	Store     *store.Store
	Registry  *task.TaskRegistry
	Approvers *task.ApproverRegistry
	Titler    Titler // optional; nil keeps the truncation title

	wg sync.WaitGroup
}

type Hooks struct {
	OnStarted func()                  // after the task is registered, before submit
	OnChunk   func(*task.Chunk) error // an error aborts the task (e.g. client gone)
}

type Request struct {
	ConversationID string
	TaskID         string

	Prompt   string
	Approver agent.Approver
}

type Result struct {
	NodeID string

	Status string // task.StatusCompleted | StatusFailed | StatusCancelled
	Answer string
	Model  string
	Err    error
}

func (s *Service) Run(ctx context.Context, req Request, hooks Hooks) Result {
	r := &run{service: s, req: req, persist: req.ConversationID != ""}

	r.saveUserMessage()
	r.registerTask()
	if req.Approver != nil && s.Approvers != nil {
		s.Approvers.Register(req.TaskID, req.Approver)
		defer s.Approvers.Remove(req.TaskID)
	}
	// Safety net for panics and early returns
	defer func() {
		if !r.finished {
			r.finish(task.StatusFailed, errors.New("ended unexpectedly"))
		}
	}()

	if hooks.OnStarted != nil {
		hooks.OnStarted()
	}

	stream, err := s.Mgr.SubmitTask(ctx, &task.Spec{
		ID: req.TaskID, Goal: req.Prompt, ChatID: req.ConversationID,
	})
	if err != nil {
		return r.fail(ctx, err)
	}

	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			return r.finish(task.StatusCompleted, nil)
		}
		if err != nil {
			return r.fail(ctx, err)
		}
		if chunk.Error != "" {
			return r.fail(ctx, errors.New(chunk.Error))
		}

		r.track(chunk)

		if hooks.OnChunk != nil {
			if herr := hooks.OnChunk(chunk); herr != nil {
				return r.fail(ctx, fmt.Errorf("client disconnected: %w", herr))
			}
		}
		if chunk.Done {
			return r.finish(task.StatusCompleted, nil)
		}
	}
}

// Lazily creates the conversation, then stores the prompt
func (r *run) saveUserMessage() {
	if !r.persist {
		return
	}
	st := r.service.Store
	id := r.req.ConversationID

	if _, err := st.GetConversation(bg, id); err != nil {
		r.fallback = title(r.req.Prompt)
		if _, cerr := st.CreateConversation(bg, id, r.fallback); cerr != nil {
			log.Printf("chat: create conversation: %v", cerr)
		} else {
			r.newConv = true
		}
	}

	r.userMsgID = fmt.Sprintf("msg-%d-user", time.Now().UnixNano())
	_, err := st.CreateMessage(bg, &models.Message{
		ID: r.userMsgID, ConversationID: id, Role: "user", Content: r.req.Prompt,
	})
	if err != nil {
		log.Printf("chat: save user message: %v", err)
		return
	}
	r.userSaved = true
}

// Lets a short-lived CLI process wait for in-flight title jobs
func (s *Service) Drain(ctx context.Context) {
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// TODO: review
var _ Titler = (*manager.Manager)(nil)
