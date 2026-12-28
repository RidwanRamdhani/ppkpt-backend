package audit

// AllActions mengembalikan daftar aksi audit yang dikenal, dipakai endpoint
// filter agar frontend tidak perlu menyalin daftar konstanta.
func AllActions() []string {
	return []string{
		ActionLoginSuccess, ActionLoginFailed, ActionAccountLocked, ActionLogout,
		ActionPasswordChanged, ActionUserCreated, ActionUserDeactivated,
		ActionMFASuccess, ActionMFAFailed, ActionMFAEnrolled, ActionMFADisabled,
		ActionMFARecoveryUsed, ActionMFARecoveryCodesRegenerated, ActionMFAResetByAdmin,
		ActionReportSubmitted, ActionReportCompleted, ActionStatusChecked,
		ActionStatusChanged, ActionNotificationSent,
		ActionCaseCreated, ActionCaseTaken, ActionCaseAssigned, ActionCaseDeadlineSet, ActionCaseViewed,
		ActionAssignmentLetterIssued, ActionAssignmentLetterSigned, ActionAssignmentLetterDownloaded,
		ActionMinutesGenerated,
		ActionVerificationRecorded, ActionPartyAdded, ActionPartyUpdated,
		ActionReviewRecorded, ActionReviewContinued, ActionReviewClosed,
		ActionExamSessionCreated, ActionEvidenceUploaded, ActionEvidenceDownloaded, ActionEvidenceRejected,
		ActionDeadlineWarningSent, ActionCaseConditionChanged, ActionReferralCreated,
		ActionReferralUpdated, ActionRecoveryRecorded, ActionConclusionSaved,
		ActionConclusionSubmitted, ActionDecisionRecorded, ActionDeliveryRecorded,
		ActionCaseClosed, ActionForbiddenAccess, ActionAuditViewed,
		ActionDeadlineConfigChanged,
	}
}

// KnownAction melaporkan apakah action termasuk daftar yang dikenal.
func KnownAction(action string) bool {
	for _, candidate := range AllActions() {
		if candidate == action {
			return true
		}
	}
	return false
}
