package application

import (
	"context"
	"errors"
	"strings"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// AdmitExtensionWorkCaller refuses a trusted service's creation of a Work under
// a Work Caller of a kind Agent defines: such a Work is a Standalone Work,
// which only its owner starts through the public Work API.
func (a *Application) AdmitExtensionWorkCaller(caller domain.WorkCaller) error {
	return domain.AdmitExtensionWorkCaller(caller)
}

// admitDelegatedControl admits a trusted service acting on its owner's behalf
// only on an Extension Work: the private API's one trusted credential is the
// extension's, which defines every kind Agent does not. An unknown Work is
// left to the command, which reports it.
func (a *Application) admitDelegatedControl(ctx context.Context, workID string) error {
	if strings.TrimSpace(workID) == "" {
		return nil
	}
	work, err := a.Works.Get(ctx, strings.TrimSpace(workID))
	if errors.Is(err, domain.ErrWorkNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return work.AdmitDelegatedControl()
}

// The delegated controls are the Work controls of the private API: each
// admits the trusted service on an Extension Work only, then applies the
// control for the subject it names.

// PrepareDelegatedWorkExecution prepares a Work's next execution. A creation
// it carries creates the Work, under an Extension Work Caller, with that
// execution as its first; otherwise the Work must be an Extension Work.
func (a *Application) PrepareDelegatedWorkExecution(ctx context.Context, input command.PrepareWorkExecution, creation *command.CreateWork) (string, error) {
	if creation != nil {
		if err := a.AdmitExtensionWorkCaller(creation.WorkCaller); err != nil {
			return "", err
		}
		return a.Commands.CreateWork.Handle(ctx, *creation)
	}
	if err := a.admitDelegatedControl(ctx, input.WorkID); err != nil {
		return "", err
	}
	return a.Commands.PrepareWorkExecution.Handle(ctx, input)
}

// ResumeDelegatedWork asks for the Work's next start, resuming it.
func (a *Application) ResumeDelegatedWork(ctx context.Context, request command.StartWork) error {
	if err := a.admitDelegatedControl(ctx, request.WorkID); err != nil {
		return err
	}
	return a.Commands.ResumeWork.Handle(ctx, request)
}

// RestartDelegatedWork asks for the Work's next start, from a fresh session.
func (a *Application) RestartDelegatedWork(ctx context.Context, request command.StartWork) error {
	if err := a.admitDelegatedControl(ctx, request.WorkID); err != nil {
		return err
	}
	_, err := a.Commands.RestartWork.Handle(ctx, request)
	return err
}

// StopDelegatedWork stops the Work.
func (a *Application) StopDelegatedWork(ctx context.Context, request command.WorkControl) error {
	if err := a.admitDelegatedControl(ctx, request.WorkID); err != nil {
		return err
	}
	return a.Commands.StopWork.Handle(ctx, request)
}

// CloseDelegatedWork closes the Work permanently.
func (a *Application) CloseDelegatedWork(ctx context.Context, request command.WorkControl) error {
	if err := a.admitDelegatedControl(ctx, request.WorkID); err != nil {
		return err
	}
	return a.Commands.CloseWork.Handle(ctx, request)
}

// DeliverDelegatedInput hands input to the Work.
func (a *Application) DeliverDelegatedInput(ctx context.Context, request command.DeliverWorkInput) (command.InputHandOff, error) {
	if err := a.admitDelegatedControl(ctx, request.WorkID); err != nil {
		return "", err
	}
	return a.Commands.DeliverInput.Deliver(ctx, request)
}

// RespondToDelegatedInteraction answers an interaction the Work's Agent
// raised.
func (a *Application) RespondToDelegatedInteraction(ctx context.Context, request command.RespondWorkInteraction) error {
	if err := a.admitDelegatedControl(ctx, request.WorkID); err != nil {
		return err
	}
	return a.Commands.RespondToInteraction.Handle(ctx, request)
}

// EndDelegatedWorkExecution ends the Work's current execution.
func (a *Application) EndDelegatedWorkExecution(ctx context.Context, request command.EndWorkExecution) error {
	if err := a.admitDelegatedControl(ctx, request.WorkID); err != nil {
		return err
	}
	return a.Commands.EndWorkExecution.Handle(ctx, request)
}
