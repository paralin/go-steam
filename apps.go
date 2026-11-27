package steam

import (
	"context"
	"sync"

	protobuf "github.com/aperturerobotics/protobuf-go-lite"
	"github.com/paralin/go-steam/keyvalues"
	. "github.com/paralin/go-steam/protocol"
	. "github.com/paralin/go-steam/protocol/protobuf"
	. "github.com/paralin/go-steam/protocol/steamlang"
	"github.com/pkg/errors"
)

// Apps reads Steam's product info system (PICS): which apps and packages
// changed since a change number, their access tokens, and their product info.
// Each request waits for its own answers by job ID until its context ends; a
// request on a disconnected client waits for its context.
type Apps struct {
	// client sends requests and allocates their job IDs.
	client *Client

	// mtx guards jobs.
	mtx sync.Mutex
	// jobs holds each waiting request's answers by its job ID.
	jobs map[JobId]*appsJob
}

// appsJob collects one request's answers until its caller takes them.
type appsJob struct {
	// answers are decoded answers the caller has not taken yet.
	answers []protobuf.Message
	// ready holds a signal while answers is nonempty.
	ready chan struct{}
}

// newApps constructs the product info handler for client.
func newApps(client *Client) *Apps {
	return &Apps{client: client, jobs: make(map[JobId]*appsJob)}
}

// ChangesSince asks which apps and packages changed after change number
// since. Steam answers with its current change number, and sets
// ForceFullUpdate instead of listing changes when since is zero or too old.
func (a *Apps) ChangesSince(ctx context.Context, since uint32, apps, packages bool) (*CMsgClientPICSChangesSinceResponse, error) {
	request := &CMsgClientPICSChangesSinceRequest{
		SinceChangeNumber:      &since,
		SendAppInfoChanges:     &apps,
		SendPackageInfoChanges: &packages,
	}
	var response *CMsgClientPICSChangesSinceResponse
	err := a.request(ctx, EMsg_ClientPICSChangesSinceRequest, request, func(answer protobuf.Message) bool {
		response, _ = answer.(*CMsgClientPICSChangesSinceResponse)
		return response != nil
	})
	return response, err
}

// AccessTokens asks for the access tokens of apps and packages. Steam grants
// a token for each one the account may read and lists the rest as denied.
func (a *Apps) AccessTokens(ctx context.Context, appIDs, packageIDs []uint32) (*CMsgClientPICSAccessTokenResponse, error) {
	request := &CMsgClientPICSAccessTokenRequest{Appids: appIDs, Packageids: packageIDs}
	var response *CMsgClientPICSAccessTokenResponse
	err := a.request(ctx, EMsg_ClientPICSAccessTokenRequest, request, func(answer protobuf.Message) bool {
		response, _ = answer.(*CMsgClientPICSAccessTokenResponse)
		return response != nil
	})
	return response, err
}

// ProductInfo asks for product info and returns every part of Steam's answer,
// in arrival order, once a part reports that none is pending.
func (a *Apps) ProductInfo(ctx context.Context, request *CMsgClientPICSProductInfoRequest) ([]*CMsgClientPICSProductInfoResponse, error) {
	var parts []*CMsgClientPICSProductInfoResponse
	err := a.request(ctx, EMsg_ClientPICSProductInfoRequest, request, func(answer protobuf.Message) bool {
		part, ok := answer.(*CMsgClientPICSProductInfoResponse)
		if !ok {
			return false
		}
		parts = append(parts, part)
		return !part.GetResponsePending()
	})
	return parts, err
}

// AppKeyValues decodes an app's product info buffer and returns its appinfo
// node, whose children are sections such as common, config and depots. It
// fails for an app sent without its buffer, as a metadata-only answer is.
func AppKeyValues(app *CMsgClientPICSProductInfoResponse_AppInfo) (*keyvalues.KeyValue, error) {
	// Require the buffer before decoding it.
	if len(app.GetBuffer()) == 0 {
		return nil, errors.Errorf("app %d product info has no buffer", app.GetAppid())
	}
	root, err := keyvalues.Parse(app.GetBuffer())
	if err != nil {
		return nil, errors.Wrapf(err, "app %d product info", app.GetAppid())
	}

	// Return the appinfo node the buffer wraps its sections in.
	info := root.Child("appinfo")
	if info == nil {
		return nil, errors.Errorf("app %d product info has no appinfo node", app.GetAppid())
	}
	return info, nil
}

// request sends body as eMsg under a new job ID and hands each answer to take
// until take reports the request complete or ctx ends.
func (a *Apps) request(ctx context.Context, eMsg EMsg, body protobuf.Message, take func(protobuf.Message) bool) error {
	// Register the job before sending, so a fast answer finds it.
	id := a.client.GetNextJobId()
	job := &appsJob{ready: make(chan struct{}, 1)}
	a.mtx.Lock()
	a.jobs[id] = job
	a.mtx.Unlock()
	defer func() {
		a.mtx.Lock()
		delete(a.jobs, id)
		a.mtx.Unlock()
	}()

	// Send the request.
	msg := NewClientMsgProtobuf(eMsg, body)
	msg.SetSourceJobId(id)
	a.client.Write(msg)

	// Take answers as they arrive until the request completes.
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-job.ready:
		}
		a.mtx.Lock()
		answers := job.answers
		job.answers = nil
		a.mtx.Unlock()
		for _, answer := range answers {
			if take(answer) {
				return nil
			}
		}
	}
}

// HandlePacket decodes product info answers and queues each for the request
// whose job it targets. An answer for no waiting request is dropped.
func (a *Apps) HandlePacket(packet *Packet) {
	// Decode only product info answers.
	var answer protobuf.Message
	switch packet.EMsg {
	case EMsg_ClientPICSChangesSinceResponse:
		answer = new(CMsgClientPICSChangesSinceResponse)
	case EMsg_ClientPICSAccessTokenResponse:
		answer = new(CMsgClientPICSAccessTokenResponse)
	case EMsg_ClientPICSProductInfoResponse:
		answer = new(CMsgClientPICSProductInfoResponse)
	default:
		return
	}
	packet.ReadProtoMsg(answer)

	// Queue the answer and wake its request without blocking the reader.
	a.mtx.Lock()
	defer a.mtx.Unlock()
	job := a.jobs[packet.TargetJobId]
	if job == nil {
		return
	}
	job.answers = append(job.answers, answer)
	select {
	case job.ready <- struct{}{}:
	default:
	}
}

// _ is a type assertion
var _ PacketHandler = (*Apps)(nil)
