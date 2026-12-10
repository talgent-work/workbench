package messagedelivery

import (
	"context"

	"github.com/samber/oops"
	"google.golang.org/protobuf/encoding/protojson"

	streamgatewaypublicv1 "github.com/talgent-work/contracts/gen/go/streamgateway/public/v1"
	pkgnats "github.com/talgent-work/workbench/internal/pkg/nats"
)

var draftProtoJSON = protojson.MarshalOptions{UseProtoNames: true}

// DraftNATSPublisher tells a Work's live readers part or all of a Message
// Draft. A frame is never stored; a reader that misses one recovers from the
// next frame at offset 0.
type DraftNATSPublisher struct {
	conn natsConnector
}

var _ DraftPublisher = (*DraftNATSPublisher)(nil)

func NewDraftNATSPublisher(conn natsConnector) *DraftNATSPublisher {
	return &DraftNATSPublisher{conn: conn}
}

func (p *DraftNATSPublisher) PublishDraft(_ context.Context, frame *streamgatewaypublicv1.MessageDraftFrame) error {
	raw, err := draftProtoJSON.Marshal(frame)
	if err != nil {
		return oops.Wrap(err)
	}
	nc, err := p.conn.Conn()
	if err != nil {
		return err
	}
	return oops.With("agent_work_id", frame.GetAgentWorkId()).Wrap(nc.Publish(draftSubject(frame.GetAgentWorkId()), raw))
}

func draftSubject(workID string) string {
	return pkgnats.WorkSubject(workID, pkgnats.WorkMessageDraftFrames)
}
