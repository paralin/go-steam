package steam

import (
	"bytes"
	"testing"
	"time"

	protobuf "github.com/aperturerobotics/protobuf-go-lite"
	"github.com/paralin/go-steam/protocol"
	steampb "github.com/paralin/go-steam/protocol/protobuf"
	"github.com/paralin/go-steam/protocol/steamlang"
)

// TestProductInfoCollectsParts returns every part of a split answer, and
// only the parts that target the request's job.
func TestProductInfoCollectsParts(t *testing.T) {
	// Answer the first job in two parts, with a stray answer between them.
	client := NewClient()
	answer := func(job protocol.JobId, appID uint32, pending bool) *protocol.Packet {
		return jobPacket(t, job, steamlang.EMsg_ClientPICSProductInfoResponse, &steampb.CMsgClientPICSProductInfoResponse{
			Apps:            []*steampb.CMsgClientPICSProductInfoResponse_AppInfo{{Appid: &appID}},
			ResponsePending: &pending,
		})
	}
	go func() {
		// Wait for the request to register before answering it.
		for {
			client.Apps.mtx.Lock()
			registered := client.Apps.jobs[1] != nil
			client.Apps.mtx.Unlock()
			if registered {
				break
			}
			time.Sleep(time.Millisecond)
		}
		client.Apps.HandlePacket(answer(1, 10, true))
		client.Apps.HandlePacket(answer(2, 99, false))
		client.Apps.HandlePacket(answer(1, 20, false))
	}()

	// The request returns both parts of its own answer in order.
	parts, err := client.Apps.ProductInfo(t.Context(), &steampb.CMsgClientPICSProductInfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 || parts[0].GetApps()[0].GetAppid() != 10 || parts[1].GetApps()[0].GetAppid() != 20 {
		t.Fatalf("parts = %v", parts)
	}
}

// jobPacket encodes body as an answer to job.
func jobPacket(t *testing.T, job protocol.JobId, msgType steamlang.EMsg, body protobuf.Message) *protocol.Packet {
	t.Helper()

	// Serialize the answer with its target job, then read it back as Steam's reader does.
	msg := protocol.NewClientMsgProtobuf(msgType, body)
	msg.SetTargetJobId(job)
	var data bytes.Buffer
	if err := msg.Serialize(&data); err != nil {
		t.Fatal(err)
	}
	packet, err := protocol.NewPacket(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return packet
}
