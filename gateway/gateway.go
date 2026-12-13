package gateway

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/cognivision/gateway/database"
	"github.com/cognivision/gateway/interpreter"
	types "github.com/cognivision/gateway/proto"
	"github.com/cognivision/gateway/server"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/protobuf/proto"
)

type Gateway struct {
	// server represents the http server.
	server *server.Server
	// db represents the database which is used for streaming and storage.
	db *database.Db

	interpreter *interpreter.Ipt

	// mu is used for avoiding race conditions when functions access pending map.
	mu sync.Mutex
	// pending stores the current processing client request's id with its client
	// so that when result is ready it can send to the client.
	pending map[string]*server.Client
}

// NewGateway takes server and database address and returns new gateway object.
func NewGateway(ctx context.Context, serverPort string, dbAddr string) *Gateway {
	gw := new(Gateway)
	gw.server = server.NewServer(serverPort)
	gw.db = database.NewDb(dbAddr)
	ipt, err := interpreter.NewIpt(ctx, os.Getenv("GEMINI_API_KEY"))
	if err != nil {
		logrus.Debugf("unable to create interpreter: %v", err)
	}
	gw.interpreter = ipt
	gw.pending = make(map[string]*server.Client)

	return gw
}

func (gw *Gateway) Start(ctx context.Context) error {
	// connect to database
	if err := gw.db.Connect(ctx); err != nil {
		return err
	}
	logrus.Infof("connected to database on: %s", gw.db.Addr())

	defer func() {
		gw.db.Disconnect()
		logrus.Info("database disconnected successfully.")
	}()

	// covers the second half cycle
	// reads data from inference server
	// and then writes to client.
	go gw.readResults(ctx)

	// Covers the first half of the pipeline
	// reads data from client and then streams to
	// models.
	return gw.server.Start(ctx, gw.readAndPush)
}

func (gw *Gateway) readAndPush(ctx context.Context, c *server.Client, data []byte) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cr := new(types.ClientRequest)

	if err := proto.Unmarshal(data, cr); err != nil {
		logrus.Debugf("unable to decode client request: %v", err)
		return
	}

	// Todo: For now this is fine, we want some simpler and shorter id's.
	id := uuid.NewString()[:8]

	if err := gw.db.Set(ctx, id, cr.Img); err != nil {
		logrus.Debugf("unable to store image: %v", err)
		return
	}

	gw.registerPending(id, c)

	req := new(types.RedisRequest)
	req.Id = id
	req.Prompt = cr.Prompt

	if _, err := gw.db.PushToStrem(ctx, req); err != nil {
		logrus.Debugf("unable to push request to stream: %v", err)
		gw.popPending(id)
		return
	}
}

// readResults reads results from stream,
// and writes to the respected client.
func (gw *Gateway) readResults(ctx context.Context) {
	resultChan := gw.db.PullFromStream(ctx)

	for r := range resultChan {

		// Remove the id from pending map.
		c, ok := gw.popPending(r.Id)

		// If ID is not in the pending map, skip it.
		if !ok {
			logrus.Debugf("cannot find result with id: %v", r.Id)
			continue
		}

		detections := r.GetInference().GetDetections().String()
		imgSize := fmt.Sprintf("%d x %d", r.GetInference().GetImgHeight(), r.GetInference().GetImgWidth())
		prompt := r.GetPrompt()

		reply, err := gw.interpreter.Interpret(ctx, detections, prompt, imgSize)
		if err != nil {
			logrus.Debugf("unable to interpret reply: %v", err)
		}

		result := new(types.Result)

		result.Id = r.GetId()
		result.Reply = reply
		result.Inference = r.GetInference()

		t := time.Now()
		result.Time = t.Format("03:04 PM")
		result.Date = t.Format("2 Jan")

		if err := gw.server.Write(c, result); err != nil {
			logrus.Errorf("unable to write to client: %v", err)
		}

		go gw.db.Delete(ctx, result.GetId())
	}
}

func (gw *Gateway) registerPending(id string, c *server.Client) {
	gw.mu.Lock()
	defer gw.mu.Unlock()

	gw.pending[id] = c
}

// popPending helds the lock and deletes the message with given Id.
// If pending is already in use it blocks until the lock is released.
func (gw *Gateway) popPending(id string) (*server.Client, bool) {
	// Waits if lock is in use.
	gw.mu.Lock()
	// Unlock when done.
	defer gw.mu.Unlock()

	// Extract the client with the given ID.
	c, ok := gw.pending[id]
	if ok {
		delete(gw.pending, id)
		logrus.Debugf("result removed from pending, id: %v", id)
	}

	return c, ok
}
