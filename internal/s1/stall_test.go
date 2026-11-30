package s1_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/ellanetworks/core/s1ap"
	"github.com/ellanetworks/core/sctp"
	"github.com/ellanetworks/mocn/internal/s1"
)

func TestStalledMMEDoesNotBlockAnotherOperatorOnASharedRadio(t *testing.T) {
	t.Parallel()

	skipWithoutSCTP(t)

	x := startTwoOperatorsWith(t, s1.Config{CoreWriteStall: time.Second},
		operatorA("127.0.0.130"), operatorB("127.0.0.131"))

	go func() {
		for range x.enbAB.Msgs {
		}
	}()

	big := bytes.Repeat([]byte{0x07}, 8000)

	for i := range 500 {
		msg := initialUE(t, s1ap.ENBUES1APID(100+i))
		msg.NASPDU = big
		sendRetrying(t, x.enbAB, msg)
	}

	x.enbAB.Send(t, initialUEIn(t, 1, "002002", 1))

	deadline := time.After(20 * time.Second)

	for {
		select {
		case f := <-x.mmeB.Msgs:
			if m, ok := f.PDU.(*s1ap.InitiatingMessage); ok && m.ProcedureCode == s1ap.ProcInitialUEMessage {
				return
			}
		case <-deadline:
			t.Fatal("operator B's INITIAL UE MESSAGE never reached MME B while MME A was stalled")
		}
	}
}

func sendRetrying(t *testing.T, p *peer, msg interface{ Marshal() ([]byte, error) }) {
	t.Helper()

	b, err := msg.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	info := &sctp.SndRcvInfo{PPID: sctp.PPIDWireOrder(s1.PPID)}
	stop := time.Now().Add(20 * time.Second)

	for {
		_, err := p.Conn.WriteMsg(b, info)
		if err == nil {
			return
		}

		if time.Now().After(stop) {
			t.Fatal(err)
		}

		time.Sleep(time.Millisecond)
	}
}
