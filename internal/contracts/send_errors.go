package contracts

import "errors"

// AmbiguousSendError означает, что письмо могло быть принято сервером, но
// подтверждение не получено. Автоматически повторять такую отправку нельзя:
// это создаст дубль. Пользователь увидит ошибку и сможет проверить
// «Отправленные» и отправить письмо вручную, если его там нет.
type AmbiguousSendError struct {
	Err error
}

func (e *AmbiguousSendError) Error() string {
	return "результат отправки неизвестен, проверьте «Отправленные»: " + e.Err.Error()
}

func (e *AmbiguousSendError) Unwrap() error {
	return e.Err
}

// IsAmbiguousSendError сообщает, попал ли вызов в неопределённое состояние.
func IsAmbiguousSendError(err error) bool {
	var target *AmbiguousSendError
	return errors.As(err, &target)
}
