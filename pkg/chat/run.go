package chat

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/task"
)

// Holds the state of one Service.Run call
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

// Adds the task to the live registry and the database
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

// Records one chunk: answer text, placement, and registry status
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

	// A bare approval request with no placement info changes nothing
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
		// Discard semantics: the turn leaves history entirely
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

// Maps an error to cancelled (the caller stopped it) or failed
func (r *run) fail(ctx context.Context, err error) Result {
	if ctx.Err() != nil {
		return r.finish(task.StatusCancelled, nil)
	}
	return r.finish(task.StatusFailed, err)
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
