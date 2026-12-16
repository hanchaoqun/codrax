package tracefence

import "regexp"

var (
	frameAssertion              = regexp.MustCompile(`(?i)共同拉长|直接导致.{0,12}掉帧|拖长(?:了)?(?:本|这[一]?)帧|(?:使|令)(?:本|这[一]?)帧(?:从|.{0,45}(?:延迟|耗时|横跨|掉帧))|(?:本帧|这[一]?帧|帧)(?:的)?(?:时长|耗时|延迟).{0,16}(?:被推高|被拉长|被拖长|因此增加)|真正(?:压住|拖长|耽误|卡住).{0,12}?(?:的[，,]?\s*是|的是)|(?:directly )?(?:caused|prolonged|delayed) (?:this |the )?frame|what actually (?:delayed|blocked) the frame was`)
	lockHolderAssertion         = regexp.MustCompile(`(?i)持(?:有者(?:是|为|长时间不释放)|锁[方者](?:是|为|在|执行)|锁阻塞|有.{0,55}(?:\block\b|锁))|锁的持有方|占着锁|(?:the )?(?:lock )?holder (?:is|was|held)|held (?:the |a )?.{0,55}\block\b`)
	frameAssertionQualification = regexp.MustCompile(`(?i)不证明|不能证明|不足以证明|无法(?:证明|确认)|未证(?:实)?|未验证|仍待|未确认|尚未|不能说|可能|假设|(?:does|do|did) not (?:prove|establish)|unproven|not established|no (?:direct )?evidence|may|might|could`)
	frameAssertionClause        = regexp.MustCompile(`[^。；！？\r\n|]+`)
)

// PositiveFrameCausalAssertion detects an affirmative claim for the prose
// projection. Only the caller's typed evidence can authorize that claim.
func PositiveFrameCausalAssertion(text string) bool {
	return positiveTraceAssertion(text, frameAssertion)
}

// PositiveLockHolderAssertion identifies holder claims for a consumer to
// check against its own authority for the holder identity.
func PositiveLockHolderAssertion(text string) bool {
	return positiveTraceAssertion(text, lockHolderAssertion)
}

func positiveTraceAssertion(text string, pattern *regexp.Regexp) bool {
	for _, clause := range frameAssertionClause.FindAllString(text, -1) {
		for _, match := range pattern.FindAllStringIndex(clause, -1) {
			prefix := []rune(clause[:match[0]])
			if len(prefix) > 16 {
				prefix = prefix[len(prefix)-16:]
			}
			if !frameAssertionQualification.MatchString(string(prefix) + clause[match[0]:match[1]]) {
				return true
			}
		}
	}
	return false
}
