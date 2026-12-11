package media

import (
	"context"
	"fmt"
	"strings"

	"nodo/agent/internal/addr"
)

// DVBSource gives access to the satellite receivers. One tuned receiver feeds every input that reads it.
type DVBSource interface {
	Has(id string) bool
	// Subscribe starts reading a receiver; release must be called when done.
	Subscribe(id string) (chunks <-chan []byte, release func(), err error)
}

type dvbInput struct {
	id  string
	src DVBSource
}

// newDVBInput reads dvb://<adapter-id>[#pnr=…]: the transponder of a configured receiver.
func newDVBInput(a addr.Address, cfg Config) (Input, error) {
	id := strings.Trim(a.Rest, "/")
	if cfg.DVB == nil {
		return nil, fmt.Errorf("dvb:// is not available on this agent")
	}
	if !cfg.DVB.Has(id) {
		return nil, fmt.Errorf("unknown DVB receiver %q: create it first under Satélite", id)
	}
	return &dvbInput{id: id, src: cfg.DVB}, nil
}

func (in *dvbInput) Run(ctx context.Context, emit func([]byte)) error {
	ch, release, err := in.src.Subscribe(in.id)
	if err != nil {
		return err
	}
	defer release()
	var buf []byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case chunk, ok := <-ch:
			if !ok {
				return fmt.Errorf("the DVB receiver %q stopped", in.id)
			}
			// The chunk is shared by every reader of the receiver: give the consumer a copy it may keep working on.
			buf = append(buf[:0], chunk...)
			emit(buf)
		}
	}
}
