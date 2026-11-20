// TODO: review
package chat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/manager"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/store"
	"github.com/mae-cli/mae-core/pkg/task"
)

// Used for persistence: the request ctx may be cancelled, and these
// writes must still land.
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

// Holds the state of one Service.Run call.
type run struct {
	service *Service
	req     Request
	persist bool

	userMsgID string
	userSaved bool

	answer    strings.Builder
	lastNode  string
	lastModel string
	finished  bool
	newConv   bool
	fallback  string
}

// Lets a short-lived CLI process wait for in-flight title jobs.
func (s *Service) Drain(ctx context.Context) {
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (s *Service) Run(ctx context.Context, req Request, hooks Hooks) Result {
	r := &run{service: s, req: req, persist: req.ConversationID != ""}

	r.saveUserMessage()
	r.registerTask()
	if req.Approver != nil && s.Approvers != nil {
		s.Approvers.Register(req.TaskID, req.Approver)
		defer s.Approvers.Remove(req.TaskID)
	}
	// Safety net for panics and early returns.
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

// Lazily creates the conversation, then stores the prompt.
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

// Adds the task to the live registry and the database.
func (r *run) registerTask() {
	// Create task and register
	activeTask := &task.ActiveTask{
		ID: r.req.TaskID, ChatID: r.req.ConversationID, Goal: r.req.Prompt,
		Status: task.StatusPending, StartedAt: time.Now(),
	}
	r.service.Registry.Add(activeTask)

	if !r.persist {
		return
	}
	kind := "chat"
	if strings.HasPrefix(r.req.Prompt, "/plan ") {
		kind = "plan"
	}
	if err := r.service.Store.CreateTask(bg, r.req.TaskID, r.req.ConversationID, r.req.Prompt, kind); err != nil {
		log.Printf("chat: create task row: %v", err)
	}
}

// Records one chunk: answer text, placement, and registry status.
func (r *run) track(chunk *task.Chunk) {
	if chunk.Type == task.ChunkAnswer {
		r.answer.WriteString(chunk.Content)
	}
	if chunk.NodeID != "" {
		r.lastNode = chunk.NodeID
	}
	if chunk.Model != "" {
		r.lastModel = chunk.Model
	}

	// A bare approval request with no placement info changes nothing.
	if chunk.NodeID == "" && chunk.Model == "" && chunk.Type == task.ChunkApprovalRequest {
		return
	}

	r.service.Registry.Update(r.req.TaskID, func(t *task.ActiveTask) {
		if chunk.NodeID != "" {
			t.NodeID = chunk.NodeID
		}
		if chunk.Model != "" {
			t.Model = chunk.Model
		}
		waiting := t.Status == task.StatusAwaiting &&
			chunk.Type != task.ChunkToolResult &&
			chunk.Type != task.ChunkAnswer
		if t.NodeID != "" && !waiting {
			t.Status = task.StatusRunning
		}
	})
	if r.persist && (chunk.NodeID != "" || chunk.Model != "") {
		_ = r.service.Store.UpdateTaskPlacement(bg, r.req.TaskID, chunk.Model, chunk.NodeID)
	}
}

// Maps an error to cancelled (the caller stopped it) or failed.
func (r *run) fail(ctx context.Context, err error) Result {
	if ctx.Err() != nil {
		return r.finish(task.StatusCancelled, nil)
	}
	return r.finish(task.StatusFailed, err)
}

func (r *run) finish(status string, err error) Result {
	if r.finished {
		return Result{Status: status, Err: err}
	}
	r.finished = true

	reason := ""
	if err != nil {
		reason = err.Error()
	}

	switch status {
	case task.StatusCompleted, task.StatusFailed: // failed keeps a partial answer
		r.saveAssistant()
	case task.StatusCancelled:
		// Discard semantics: the turn leaves history entirely.
		if r.userSaved {
			if derr := r.service.Store.DeleteMessage(bg, r.userMsgID); derr != nil {
				log.Printf("chat: delete user message: %v", derr)
			}
		}
		reason = "stopped by user"
	}

	r.saveSteps()

	if status == task.StatusCompleted {
		r.service.Registry.Signal(r.req.TaskID, task.SigAnswer)
	} else {
		r.service.Registry.Signal(r.req.TaskID, task.SigError)
	}
	r.service.Registry.Finish(r.req.TaskID, status)

	if r.persist {
		if ferr := r.service.Store.FinishTask(bg, r.req.TaskID, status, reason); ferr != nil {
			log.Printf("chat: finish task: %v", ferr)
		}
	}

	if status == task.StatusCompleted {
		r.maybeTitle()
	}

	return Result{Status: status, Answer: r.answer.String(), NodeID: r.lastNode, Model: r.lastModel, Err: err}
}

func (r *run) saveAssistant() {
	if !r.persist || r.answer.Len() == 0 {
		return
	}
	m := &models.Message{
		ID:             fmt.Sprintf("msg-%d-assistant", time.Now().UnixNano()),
		ConversationID: r.req.ConversationID, Role: "assistant", Content: r.answer.String(),
	}
	if r.lastNode != "" {
		m.NodeID = &r.lastNode
	}
	if r.lastModel != "" {
		m.Model = &r.lastModel
	}
	if _, err := r.service.Store.CreateMessage(bg, m); err != nil {
		log.Printf("chat: save assistant message: %v", err)
	}
}

func (r *run) saveSteps() {
	if !r.persist {
		return
	}
	t, ok := r.service.Registry.Get(r.req.TaskID)
	if !ok {
		return
	}
	if err := r.service.Store.SaveTaskSteps(bg, r.req.TaskID, t.ClipSteps()); err != nil {
		log.Printf("chat: save steps: %v", err)
	}
}

func (r *run) maybeTitle() {
	s := r.service
	if s.Titler == nil || !r.persist || !r.newConv {
		return
	}
	prompt := cleanPrompt(r.req.Prompt)
	if utf8.RuneCountInString(prompt) <= titleMax {
		return // the fallback already is the full prompt
	}
	convID, fallback := r.req.ConversationID, r.fallback

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			if p := recover(); p != nil {
				log.Printf("chat: title panic: %v", p)
			}
		}()
		ctx, cancel := context.WithTimeout(bg, 30*time.Second)
		defer cancel()

		t, err := s.Titler.Title(ctx, prompt)
		if err != nil || t == "" {
			log.Printf("chat: title skipped: %v", err)
			return
		}
		if _, err := s.Store.UpdateConversationTitleIf(ctx, convID, fallback, t); err != nil {
			log.Printf("chat: save title: %v", err)
		}
	}()
}

func cleanPrompt(p string) string {
	p = strings.TrimPrefix(strings.TrimSpace(p), "/plan ")
	return strings.Join(strings.Fields(p), " ") // also kills newlines
}

func title(prompt string) string {
	r := []rune(cleanPrompt(prompt))
	if len(r) == 0 {
		return "Untitled"
	}
	if len(r) > titleMax {
		return string(r[:titleMax]) + "..."
	}
	return string(r)
}

// TODO: review
var _ Titler = (*manager.Manager)(nil)
