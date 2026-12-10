package agent

import (
	"log/slog"
	"testing"

	"github.com/go-jimu/components/message"
	"github.com/stretchr/testify/require"

	accountintegrationv1 "github.com/talgent-work/contracts/gen/go/account/integration/v1"
	computerintegrationv1 "github.com/talgent-work/contracts/gen/go/computer/integration/v1"
	marketplaceintegrationv1 "github.com/talgent-work/contracts/gen/go/marketplace/integration/v1"
	storageintegrationv1 "github.com/talgent-work/contracts/gen/go/storage/integration/v1"
	"github.com/talgent-work/workbench/internal/pkg/messagebus"
)

// Every Integration Message Agent consumes is bound to a handler of its own
// consumer group, and resolves to its payload in the shared registry.
func TestEveryConsumedMessageIsBound(t *testing.T) {
	bus := messagebus.Option{Brokers: []string{"127.0.0.1:9092"}}
	payloads := message.NewPayloadRegistry()
	logger := slog.New(slog.DiscardHandler)
	build := []func() (*messagebus.Consumer, error){
		func() (*messagebus.Consumer, error) {
			return newApplicationRemovalConsumer(ApplicationRemovalConfig{}, bus, payloads, nil, logger)
		},
		func() (*messagebus.Consumer, error) {
			return newCredentialChangeConsumer(CredentialChangeConfig{}, bus, payloads, nil, logger)
		},
		func() (*messagebus.Consumer, error) {
			return newInputChangeConsumer(InputChangeConfig{}, bus, payloads, nil, logger)
		},
		func() (*messagebus.Consumer, error) {
			return newDeskAssignmentConsumer(DeskAssignmentConfig{}, bus, payloads, nil, logger)
		},
		func() (*messagebus.Consumer, error) {
			return newComputerPresenceConsumer(ComputerPresenceConfig{}, bus, payloads, nil, nil, logger)
		},
	}
	consumed := map[string][]string{}
	for _, newConsumer := range build {
		consumer, err := newConsumer()
		require.NoError(t, err)
		consumed[consumer.Group] = consumer.Topics
	}

	kind := func(m message.Kind) string { return string(m) }
	require.Equal(t, map[string][]string{
		defaultApplicationRemovalGroup: {kind(message.KindOf(&accountintegrationv1.ApplicationRemovedV1{}))},
		defaultCredentialChangeGroup:   {kind(message.KindOf(&marketplaceintegrationv1.CredentialChangedV1{}))},
		defaultInputChangeGroup:        {kind(message.KindOf(&storageintegrationv1.FileChangedV1{}))},
		defaultDeskAssignmentGroup:     {kind(message.KindOf(&computerintegrationv1.DeskAssignedV1{}))},
		defaultComputerPresenceGroup: {
			kind(message.KindOf(&computerintegrationv1.ComputerBecameUnreachableV1{})),
			kind(message.KindOf(&computerintegrationv1.ComputerBecameReachableV1{})),
			kind(message.KindOf(&computerintegrationv1.ComputerRemovedV1{})),
		},
	}, consumed)
	for _, topics := range consumed {
		for _, topic := range topics {
			_, err := payloads.Resolve(message.Kind(topic))
			require.NoError(t, err, topic)
		}
	}
}
