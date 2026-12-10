package routing

import (
	"net/http"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/talgent-work/contracts/gen/go/dispatcher/private/v1/dispatcherprivatev1connect"
)

// PeerClients forwards a call to the replica that owns its Work, through the
// shared HTTP transport, which owns connection pooling and cancellation.
type PeerClients struct{ http *http.Client }

func NewPeerClients(client *http.Client) *PeerClients { return &PeerClients{http: client} }

func (c *PeerClients) ForAddress(address string) dispatcherprivatev1connect.ExecutionServiceClient {
	return dispatcherprivatev1connect.NewExecutionServiceClient(connect.NewClient(connecthttp.NewTransport(c.http, "http://"+address, connecthttp.WithReadMaxBytes(0))))
}
