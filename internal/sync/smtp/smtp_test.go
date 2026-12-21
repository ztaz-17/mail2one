package smtp

import (
	"errors"
	"net/textproto"
	"testing"

	"mail2one/internal/contracts"
)

func TestClassifyDataCloseError(t *testing.T) {
	rejected := &textproto.Error{Code: 550, Msg: "rejected"}
	err := classifyDataCloseError(rejected)
	if contracts.IsAmbiguousSendError(err) {
		t.Fatalf("отказ SMTP не должен считаться неопределённым: %v", err)
	}

	broken := errors.New("unexpected EOF")
	err = classifyDataCloseError(broken)
	if !contracts.IsAmbiguousSendError(err) {
		t.Fatalf("обрыв после точки должен быть неопределённым: %v", err)
	}
}
