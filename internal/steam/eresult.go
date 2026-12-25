package steam

import "fmt"

// EResult represents Steam's EResult status codes.
type EResult int32

const (
	EResultInvalid                             EResult = 0
	EResultOK                                  EResult = 1
	EResultFail                                EResult = 2
	EResultNoConnection                        EResult = 3
	EResultInvalidPassword                     EResult = 5
	EResultLoggedInElsewhere                   EResult = 6
	EResultInvalidProtocolVer                  EResult = 7
	EResultInvalidParam                        EResult = 8
	EResultFileNotFound                        EResult = 9
	EResultBusy                                EResult = 10
	EResultInvalidState                        EResult = 11
	EResultInvalidName                         EResult = 12
	EResultInvalidEmail                        EResult = 13
	EResultDuplicateName                       EResult = 14
	EResultAccessDenied                        EResult = 15
	EResultTimeout                             EResult = 16
	EResultBanned                              EResult = 17
	EResultAccountNotFound                     EResult = 18
	EResultInvalidSteamID                      EResult = 19
	EResultServiceUnavailable                  EResult = 20
	EResultNotLoggedOn                         EResult = 21
	EResultPending                             EResult = 22
	EResultEncryptionFailure                   EResult = 23
	EResultInsufficientPrivilege               EResult = 24
	EResultLimitExceeded                       EResult = 25
	EResultRevoked                             EResult = 26
	EResultExpired                             EResult = 27
	EResultAlreadyRedeemed                     EResult = 28
	EResultDuplicateRequest                    EResult = 29
	EResultAlreadyOwned                        EResult = 30
	EResultIPNotFound                          EResult = 31
	EResultPersistFailed                       EResult = 32
	EResultLockingFailed                       EResult = 33
	EResultLogonSessionReplaced                EResult = 34
	EResultConnectFailed                       EResult = 35
	EResultHandshakeFailed                     EResult = 36
	EResultIOFailure                           EResult = 37
	EResultRemoteDisconnect                    EResult = 38
	EResultShoppingCartNotFound                EResult = 39
	EResultBlocked                             EResult = 40
	EResultIgnored                             EResult = 41
	EResultNoMatch                             EResult = 42
	EResultAccountDisabled                     EResult = 43
	EResultServiceReadOnly                     EResult = 44
	EResultAccountNotFeatured                  EResult = 45
	EResultAdministratorOK                     EResult = 46
	EResultContentVersion                      EResult = 47
	EResultTryAnotherCM                        EResult = 48
	EResultPasswordRequiredToKickSession       EResult = 49
	EResultAlreadyLoggedInElsewhere            EResult = 50
	EResultSuspended                           EResult = 51
	EResultCancelled                           EResult = 52
	EResultDataCorruption                      EResult = 53
	EResultDiskFull                            EResult = 54
	EResultRemoteCallFailed                    EResult = 55
	EResultPasswordUnset                       EResult = 56
	EResultExternalAccountUnlinked             EResult = 57
	EResultPSNTicketInvalid                    EResult = 58
	EResultExternalAccountAlreadyLinked        EResult = 59
	EResultRemoteFileConflict                  EResult = 60
	EResultIllegalPassword                     EResult = 61
	EResultSameAsPreviousValue                 EResult = 62
	EResultAccountLogonDenied                  EResult = 63
	EResultCannotUseOldPassword                EResult = 64
	EResultInvalidLoginAuthCode                EResult = 65
	EResultAccountLogonDeniedNoMail            EResult = 66
	EResultHardwareNotCapableOfIPT             EResult = 67
	EResultIPTInitError                        EResult = 68
	EResultParentalControlRestricted           EResult = 69
	EResultFacebookQueryError                  EResult = 70
	EResultExpiredLoginAuthCode                EResult = 71
	EResultIPLoginRestrictionFailed            EResult = 72
	EResultAccountLockedDown                   EResult = 73
	EResultAccountLogonDeniedVerifiedEmailReq  EResult = 74
	EResultNoMatchingURL                       EResult = 75
	EResultBadResponse                         EResult = 76
	EResultRequirePasswordReEntry              EResult = 77
	EResultValueOutOfRange                     EResult = 78
	EResultUnexpectedError                     EResult = 79
	EResultDisabled                            EResult = 80
	EResultInvalidCEGSubmission                EResult = 81
	EResultRestrictedDevice                    EResult = 82
	EResultRegionLocked                        EResult = 83
	EResultRateLimitExceeded                   EResult = 84
	EResultAccountLoginDeniedNeedTwoFactor     EResult = 85
	EResultItemDeleted                         EResult = 86
	EResultAccountLoginDeniedThrottle          EResult = 87
	EResultTwoFactorCodeMismatch               EResult = 88
	EResultTwoFactorActivationCodeMismatch     EResult = 89
	EResultAccountAssociatedToMultiplePartners EResult = 90
	EResultNotModified                         EResult = 91
	EResultNoMobileDevice                      EResult = 92
	EResultTimeNotSynced                       EResult = 93
	EResultSMSCodeFailed                       EResult = 94
	EResultAccountLimitExceeded                EResult = 95
	EResultAccountActivityLimitExceeded        EResult = 96
	EResultPhoneActivityLimitExceeded          EResult = 97
	EResultRefundToWallet                      EResult = 98
	EResultEmailSendFailure                    EResult = 99
	EResultNotSettled                          EResult = 100
	EResultNeedCaptcha                         EResult = 101
	EResultGSLTDenied                          EResult = 102
	EResultGSOwnerDenied                       EResult = 103
	EResultInvalidItemType                     EResult = 104
	EResultIPBanned                            EResult = 105
	EResultGSLTExpired                         EResult = 106
	EResultInsufficientFunds                   EResult = 107
	EResultTooManyPending                      EResult = 108
	EResultNoSiteLicensesFound                 EResult = 109
	EResultWGNetworkSendExceeded               EResult = 110
	EResultAccountNotFriends                   EResult = 111
	EResultLimitedUserAccount                  EResult = 112
	EResultCantRemoveItem                      EResult = 113
	EResultAccountDeleted                      EResult = 114
	EResultExistingUserCancelledLicense        EResult = 115
	EResultCommunityCooldown                   EResult = 116
	EResultNoLauncherSpecified                 EResult = 117
	EResultMustAgreeToSSA                      EResult = 118
	EResultLauncherMigrated                    EResult = 119
	EResultSteamRealmMismatch                  EResult = 120
	EResultInvalidSignature                    EResult = 121
	EResultParseFailure                        EResult = 122
	EResultNoVerifiedPhone                     EResult = 123
	EResultInsufficientBattery                 EResult = 124
	EResultChargerRequired                     EResult = 125
	EResultCachedCredentialInvalid             EResult = 126
	EResultPhoneNumberIsVOIP                   EResult = 127
)

var eresultNames = map[EResult]string{
	0:   "Invalid",
	1:   "OK",
	2:   "Fail",
	3:   "NoConnection",
	5:   "InvalidPassword",
	6:   "LoggedInElsewhere",
	7:   "InvalidProtocolVer",
	8:   "InvalidParam",
	9:   "FileNotFound",
	10:  "Busy",
	11:  "InvalidState",
	12:  "InvalidName",
	13:  "InvalidEmail",
	14:  "DuplicateName",
	15:  "AccessDenied",
	16:  "Timeout",
	17:  "Banned",
	18:  "AccountNotFound",
	19:  "InvalidSteamID",
	20:  "ServiceUnavailable",
	21:  "NotLoggedOn",
	22:  "Pending",
	23:  "EncryptionFailure",
	24:  "InsufficientPrivilege",
	25:  "LimitExceeded",
	26:  "Revoked",
	27:  "Expired",
	28:  "AlreadyRedeemed",
	29:  "DuplicateRequest",
	30:  "AlreadyOwned",
	31:  "IPNotFound",
	32:  "PersistFailed",
	33:  "LockingFailed",
	34:  "LogonSessionReplaced",
	35:  "ConnectFailed",
	36:  "HandshakeFailed",
	37:  "IOFailure",
	38:  "RemoteDisconnect",
	39:  "ShoppingCartNotFound",
	40:  "Blocked",
	41:  "Ignored",
	42:  "NoMatch",
	43:  "AccountDisabled",
	44:  "ServiceReadOnly",
	45:  "AccountNotFeatured",
	46:  "AdministratorOK",
	47:  "ContentVersion",
	48:  "TryAnotherCM",
	49:  "PasswordRequiredToKickSession",
	50:  "AlreadyLoggedInElsewhere",
	51:  "Suspended",
	52:  "Cancelled",
	53:  "DataCorruption",
	54:  "DiskFull",
	55:  "RemoteCallFailed",
	56:  "PasswordUnset",
	57:  "ExternalAccountUnlinked",
	58:  "PSNTicketInvalid",
	59:  "ExternalAccountAlreadyLinked",
	60:  "RemoteFileConflict",
	61:  "IllegalPassword",
	62:  "SameAsPreviousValue",
	63:  "AccountLogonDenied",
	64:  "CannotUseOldPassword",
	65:  "InvalidLoginAuthCode",
	66:  "AccountLogonDeniedNoMail",
	67:  "HardwareNotCapableOfIPT",
	68:  "IPTInitError",
	69:  "ParentalControlRestricted",
	70:  "FacebookQueryError",
	71:  "ExpiredLoginAuthCode",
	72:  "IPLoginRestrictionFailed",
	73:  "AccountLockedDown",
	74:  "AccountLogonDeniedVerifiedEmailRequired",
	75:  "NoMatchingURL",
	76:  "BadResponse",
	77:  "RequirePasswordReEntry",
	78:  "ValueOutOfRange",
	79:  "UnexpectedError",
	80:  "Disabled",
	81:  "InvalidCEGSubmission",
	82:  "RestrictedDevice",
	83:  "RegionLocked",
	84:  "RateLimitExceeded",
	85:  "AccountLoginDeniedNeedTwoFactor",
	86:  "ItemDeleted",
	87:  "AccountLoginDeniedThrottle",
	88:  "TwoFactorCodeMismatch",
	89:  "TwoFactorActivationCodeMismatch",
	90:  "AccountAssociatedToMultiplePartners",
	91:  "NotModified",
	92:  "NoMobileDevice",
	93:  "TimeNotSynced",
	94:  "SMSCodeFailed",
	95:  "AccountLimitExceeded",
	96:  "AccountActivityLimitExceeded",
	97:  "PhoneActivityLimitExceeded",
	98:  "RefundToWallet",
	99:  "EmailSendFailure",
	100: "NotSettled",
	101: "NeedCaptcha",
	102: "GSLTDenied",
	103: "GSOwnerDenied",
	104: "InvalidItemType",
	105: "IPBanned",
	106: "GSLTExpired",
	107: "InsufficientFunds",
	108: "TooManyPending",
	109: "NoSiteLicensesFound",
	110: "WGNetworkSendExceeded",
	111: "AccountNotFriends",
	112: "LimitedUserAccount",
	113: "CantRemoveItem",
	114: "AccountDeleted",
	115: "ExistingUserCancelledLicense",
	116: "CommunityCooldown",
	117: "NoLauncherSpecified",
	118: "MustAgreeToSSA",
	119: "LauncherMigrated",
	120: "SteamRealmMismatch",
	121: "InvalidSignature",
	122: "ParseFailure",
	123: "NoVerifiedPhone",
	124: "InsufficientBattery",
	125: "ChargerRequired",
	126: "CachedCredentialInvalid",
	127: "PhoneNumberIsVOIP",
}

// String returns the human-readable EResult name.
func (r EResult) String() string {
	if name, ok := eresultNames[r]; ok {
		return name
	}
	return fmt.Sprintf("%d", int32(r))
}

// Error wraps an EResult code with an optional message.
type Error struct {
	EResult EResult
	Message string
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if name, ok := eresultNames[e.EResult]; ok {
		return name
	}
	return fmt.Sprintf("EResult %d", int32(e.EResult))
}

func newEResultError(code EResult, msg string) *Error {
	return &Error{EResult: code, Message: msg}
}
