package fault

var (
	ErrInternal       = permanent("INTERNAL", "something went wrong")
	ErrRequestInvalid = permanent("REQUEST_INVALID", "the request does not match the API")
	ErrRequestLimited = temporary("REQUEST_LIMITED", "too many requests, slow down")
	ErrRouteNotFound  = permanent("ROUTE_NOT_FOUND", "no such endpoint")

	ErrTokenInvalid       = permanent("AUTH_TOKEN_INVALID", "log in again")
	ErrServiceKeyInvalid  = permanent("AUTH_SERVICE_KEY_INVALID", "missing or wrong API key")
	ErrCredentialsInvalid = permanent("AUTH_CREDENTIALS_INVALID", "wrong username or password")
	ErrPasswordCommon     = permanent("AUTH_PASSWORD_COMMON", "that password is easy to guess")
	ErrLoginLimited       = permanent("AUTH_LOGIN_LIMITED", "too many attempts, wait and try again")

	ErrUserNotFound    = permanent("USER_NOT_FOUND", "no such user")
	ErrUsernameTaken   = permanent("USER_NAME_TAKEN", "that username is taken")
	ErrSessionNotFound = permanent("SESSION_NOT_FOUND", "no such session")

	ErrChatNotFound      = permanent("CHAT_NOT_FOUND", "no such chat")
	ErrChatKindDisabled  = permanent("CHAT_KIND_DISABLED", "this kind of chat is not available")
	ErrChatNotGroup      = permanent("CHAT_NOT_GROUP", "only groups can be changed")
	ErrChatNotBroadcast  = permanent("CHAT_NOT_BROADCAST", "only broadcasts have bans")
	ErrChatAdminRequired = permanent("CHAT_ADMIN_REQUIRED", "only an admin can do that")
	ErrChatCreatorFixed  = permanent("CHAT_CREATOR_FIXED", "not possible for the creator of the chat")
	ErrChatSendForbidden = permanent("CHAT_SEND_FORBIDDEN", "you cannot send in this chat")
	ErrMemberNotFound    = permanent("CHAT_MEMBER_NOT_FOUND", "that person is not in the chat")

	ErrRecordInvalid = permanent("RECORD_INVALID", "a queued record could not be read")

	ErrReceiptAhead      = temporary("RECEIPT_AHEAD", "the message is not saved yet")
	ErrStoreTimeout      = temporary("STORE_TIMEOUT", "storage is slow, try again")
	ErrBusUnavailable    = temporary("BUS_UNAVAILABLE", "could not queue the message, try again")
	ErrFanoutUnavailable = temporary("FANOUT_UNAVAILABLE", "live delivery failed")
	ErrIAMUnavailable    = temporary("IAM_UNAVAILABLE", "could not check access, try again")
)

func permanent(code, message string) *Error { return &Error{Code: code, Message: message} }

func temporary(code, message string) *Error {
	return &Error{Code: code, Message: message, Retryable: true}
}
