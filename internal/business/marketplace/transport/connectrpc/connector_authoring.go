package connectrpc

import (
	"context"

	marketplacepublicv1 "github.com/talgent-work/contracts/gen/go/marketplace/public/v1"
	"github.com/talgent-work/workbench/internal/business/marketplace/application"
)

func (h *Handler) ListOwnedConnectors(ctx context.Context, request *marketplacepublicv1.ListOwnedConnectorsRequest) (*marketplacepublicv1.ListOwnedConnectorsResponse, error) {
	connectors, err := h.application.ListOwnedConnectors(ctx, requester(ctx, request.GetApplicationId()))
	if err != nil {
		return nil, mapError(err)
	}
	return &marketplacepublicv1.ListOwnedConnectorsResponse{Connectors: connectorMessages(connectors)}, nil
}

func (h *Handler) AddConnector(ctx context.Context, request *marketplacepublicv1.AddConnectorRequest) (*marketplacepublicv1.AddConnectorResponse, error) {
	settings := request.GetSettings()
	detail, err := h.application.AddConnector(ctx, requester(ctx, request.GetApplicationId()), application.ConnectorAuthoring{Name: request.GetName(), Provider: request.GetProvider(),
		Transport: request.GetTransport(), URL: settings.GetUrl(), Command: settings.GetCommand(), Arguments: settings.GetArguments(),
		Description: request.GetDescription(), Category: request.GetCategory(), Icon: connectorIcon(request.GetIcon())})
	if err != nil {
		return nil, mapError(err)
	}
	return &marketplacepublicv1.AddConnectorResponse{Connector: connectorMessage(detail.Connector)}, nil
}

func (h *Handler) ChangeConnector(ctx context.Context, request *marketplacepublicv1.ChangeConnectorRequest) (*marketplacepublicv1.ChangeConnectorResponse, error) {
	settings := request.GetSettings()
	detail, err := h.application.ChangeConnector(ctx, requester(ctx, request.GetApplicationId()), application.ConnectorChange{ConnectorID: request.GetConnectorId(), Version: int(request.GetVersion()),
		URL: settings.GetUrl(), Command: settings.GetCommand(), Arguments: settings.GetArguments(), Description: request.GetDescription(), Category: request.GetCategory()})
	if err != nil {
		return nil, mapError(err)
	}
	return &marketplacepublicv1.ChangeConnectorResponse{Connector: connectorMessage(detail.Connector)}, nil
}

func (h *Handler) ChangeConnectorIcon(ctx context.Context, request *marketplacepublicv1.ChangeConnectorIconRequest) (*marketplacepublicv1.ChangeConnectorIconResponse, error) {
	detail, err := h.application.ChangeConnectorIcon(ctx, requester(ctx, request.GetApplicationId()), application.ConnectorIconChange{ConnectorID: request.GetConnectorId(), Version: int(request.GetVersion()), Icon: connectorIcon(request.GetIcon())})
	if err != nil {
		return nil, mapError(err)
	}
	return &marketplacepublicv1.ChangeConnectorIconResponse{Connector: connectorMessage(detail.Connector)}, nil
}

func (h *Handler) GetConnectorIcon(ctx context.Context, request *marketplacepublicv1.GetConnectorIconRequest) (*marketplacepublicv1.GetConnectorIconResponse, error) {
	icon, err := h.application.GetConnectorIcon(ctx, requester(ctx, request.GetApplicationId()), request.GetConnectorId())
	if err != nil {
		return nil, mapError(err)
	}
	if icon == nil {
		return &marketplacepublicv1.GetConnectorIconResponse{}, nil
	}
	return &marketplacepublicv1.GetConnectorIconResponse{Icon: &marketplacepublicv1.ConnectorIcon{MediaType: icon.MediaType, Data: icon.Data}, Digest: icon.Digest()}, nil
}

func (h *Handler) PublishConnector(ctx context.Context, request *marketplacepublicv1.PublishConnectorRequest) (*marketplacepublicv1.PublishConnectorResponse, error) {
	detail, err := h.application.PublishConnector(ctx, requester(ctx, request.GetApplicationId()), connectorCommand(request.GetConnectorId(), request.GetVersion()))
	if err != nil {
		return nil, mapError(err)
	}
	return &marketplacepublicv1.PublishConnectorResponse{Connector: connectorMessage(detail.Connector)}, nil
}

func (h *Handler) WithdrawConnector(ctx context.Context, request *marketplacepublicv1.WithdrawConnectorRequest) (*marketplacepublicv1.WithdrawConnectorResponse, error) {
	detail, err := h.application.WithdrawConnector(ctx, requester(ctx, request.GetApplicationId()), connectorCommand(request.GetConnectorId(), request.GetVersion()))
	if err != nil {
		return nil, mapError(err)
	}
	return &marketplacepublicv1.WithdrawConnectorResponse{Connector: connectorMessage(detail.Connector)}, nil
}

func (h *Handler) DeleteConnector(ctx context.Context, request *marketplacepublicv1.DeleteConnectorRequest) (*marketplacepublicv1.DeleteConnectorResponse, error) {
	if err := h.application.DeleteConnector(ctx, requester(ctx, request.GetApplicationId()), connectorCommand(request.GetConnectorId(), request.GetVersion())); err != nil {
		return nil, mapError(err)
	}
	return &marketplacepublicv1.DeleteConnectorResponse{}, nil
}

func connectorCommand(connectorID string, version uint32) application.ConnectorCommand {
	return application.ConnectorCommand{ConnectorID: connectorID, Version: int(version)}
}

func connectorIcon(icon *marketplacepublicv1.ConnectorIcon) *application.ConnectorIconImage {
	if icon == nil {
		return nil
	}
	return &application.ConnectorIconImage{MediaType: icon.GetMediaType(), Data: icon.GetData()}
}
