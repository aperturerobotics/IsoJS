package live

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
)

const (
	circleCenterX      = 180.0
	circleCenterY      = 80.0
	circleRadiusX      = 60.0
	circleRadiusY      = 40.0
	circleBaseRadius   = 4
	circleRadiusModulo = 3
	angleSpeed         = 2.0
	twoPi              = math.Pi * 2.0
	inboxBufferSize    = 8
)

// ErrUnsupportedScript is returned when LocalCompiler receives an unrecognized script.
var ErrUnsupportedScript = errors.New("unsupported script for local runtime")

// ErrRunStopped is returned when Deliver or Pause is called on a stopped live run.
var ErrRunStopped = errors.New("live run is stopped")

type programKind int

const (
	programEcho programKind = iota
	programFrames
)

type localProgram struct {
	kind programKind
}

// LocalCompiler compiles EchoScript and FramesScript into lightweight in-process live runs.
func LocalCompiler(source string, _ string) (Program, error) {
	// Match the canonical benchmark scripts by trimmed source text.
	switch strings.TrimSpace(source) {
	case strings.TrimSpace(EchoScript):
		return &localProgram{kind: programEcho}, nil
	case strings.TrimSpace(FramesScript):
		return &localProgram{kind: programFrames}, nil
	default:
		return nil, ErrUnsupportedScript
	}
}

type framesInput struct {
	// Dots is the number of animated circles per frame.
	Dots int `json:"dots"`
}

type frameMessage struct {
	// Type is the message type.
	Type string `json:"type"`
	// Frame is the frame size and timestamp posted by the program.
	Frame struct {
		T      float64 `json:"t"`
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
	} `json:"frame"`
}

// StartLive launches a goroutine-backed live run for the compiled local program.
func (p *localProgram) StartLive(inputJSON string, handler LiveHandler, _ LiveOptions) (LiveRun, error) {
	// Parse dots configuration when starting a frames program.
	dots := 0
	if p.kind == programFrames {
		var in framesInput
		if err := json.Unmarshal([]byte(inputJSON), &in); err != nil {
			return nil, fmt.Errorf("parse frames input: %w", err)
		}
		dots = in.Dots
	}

	// Clamp negative dot counts so frame rendering never allocates with a negative capacity.
	if dots < 0 {
		dots = 0
	}

	// Start the message-processing loop and return the handle.
	run := &localRun{
		kind:    p.kind,
		dots:    dots,
		handler: handler,
		inbox:   make(chan string, inboxBufferSize),
		stopCh:  make(chan struct{}),
		doneCh:  make(chan struct{}),
	}
	go run.loop()
	return run, nil
}

type localRun struct {
	kind    programKind
	dots    int
	handler LiveHandler
	inbox   chan string
	stopCh  chan struct{}
	doneCh  chan struct{}

	mu      sync.Mutex
	paused  bool
	stopped bool
}

// Deliver enqueues a JSON message for the live run unless it is paused or stopped.
func (r *localRun) Deliver(messageJSON string) error {
	// Check lifecycle state before enqueueing the message.
	r.mu.Lock()
	stopped := r.stopped
	paused := r.paused
	r.mu.Unlock()
	if stopped {
		return ErrRunStopped
	}
	if paused {
		return nil
	}

	// Deliver to the worker goroutine or abort if stopped concurrently.
	select {
	case r.inbox <- messageJSON:
		return nil
	case <-r.stopCh:
		return ErrRunStopped
	}
}

// Pause halts further message delivery to the live run.
func (r *localRun) Pause() error {
	// Mark paused under lock, failing if already stopped.
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return ErrRunStopped
	}
	r.paused = true
	return nil
}

// Stop terminates the live run goroutine and notifies the handler once.
func (r *localRun) Stop() {
	// Transition to stopped idempotently and wait for loop shutdown.
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	r.stopped = true
	close(r.stopCh)
	r.mu.Unlock()

	// Wait for the run loop to finish.
	<-r.doneCh
}

func (r *localRun) loop() {
	// Ensure completion signaling and exit callback when the loop exits.
	defer func() {
		if r.handler != nil {
			r.handler.OnExit(LiveExit{Kind: LiveExitStopped})
		}
		close(r.doneCh)
	}()

	// Process incoming host messages until stopped.
	for {
		select {
		case <-r.stopCh:
			return
		case msg := <-r.inbox:
			r.handleMessage(msg)
		}
	}
}

func (r *localRun) handleMessage(msg string) {
	// Ignore messages if no handler is attached.
	if r.handler == nil {
		return
	}

	// Echo raw messages or render draw commands for frame messages.
	if r.kind == programEcho {
		r.handler.OnPosts([]string{msg})
		return
	}
	posts, ok := renderFramePosts(msg, r.dots)
	if ok {
		r.handler.OnPosts(posts)
	}
}

func renderFramePosts(msg string, dots int) ([]string, bool) {
	// Decode the incoming message and skip non-frame events.
	var fm frameMessage
	if err := json.Unmarshal([]byte(msg), &fm); err != nil || fm.Type != "frame" {
		return nil, false
	}

	// Clamp negative dot counts so the commands slice capacity is never negative.
	if dots < 0 {
		dots = 0
	}

	// Build the background rect followed by orbiting circle commands.
	commands := make([]any, 0, dots+1)
	commands = append(commands, []any{
		"rect", 0, 0, fm.Frame.Width, fm.Frame.Height, map[string]string{"fill": "bg"},
	})
	for i := 0; i < dots; i++ {
		angle := fm.Frame.T*angleSpeed + (float64(i)*twoPi)/float64(dots)
		fill := "#ff8800"
		if i%2 != 0 {
			fill = "accent"
		}
		commands = append(commands, []any{
			"circle",
			circleCenterX + math.Cos(angle)*circleRadiusX,
			circleCenterY + math.Sin(angle)*circleRadiusY,
			circleBaseRadius + (i % circleRadiusModulo),
			map[string]string{"fill": fill},
		})
	}

	// Marshal the draw payload and pair it with the frame completion post.
	drawBytes, err := json.Marshal(map[string]any{
		"type":     "draw",
		"id":       "c",
		"commands": commands,
	})
	if err != nil {
		return nil, false
	}
	return []string{string(drawBytes), `{"type":"frame"}`}, true
}
