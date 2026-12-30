package domain

// CatalogOperations 是成果 API 分册接口目录的 14 项正式操作标识。
// 只登记标识，不在此发明受众、动作或阶段的实际取值。
var CatalogOperations = []string{
	"reserveArtifactSubmission",
	"getArtifactSubmission",
	"uploadArtifactPart",
	"getArtifactPart",
	"commitArtifactSubmission",
	"getArtifactOperation",
	"lookupArtifactCommitment",
	"listTaskArtifactVersions",
	"getArtifactVersion",
	"getArtifact",
	"acceptArtifactHeadDecision",
	"issueArtifactAccessTicket",
	"readArtifactContent",
	"headArtifactContent",
}

// CandidateOperations 是 A0 台账的 3 个默认关闭私有候选，不计入正式目录。
var CandidateOperations = []string{
	"closeArtifactOriginalWrite",
	"acquireArtifactAcceptanceHold",
	"getArtifactAcceptanceHold",
}

// IsCatalogOperation 判断是否为 14 项正式目录操作；候选一律返回 false。
func IsCatalogOperation(operation string) bool {
	for _, name := range CatalogOperations {
		if name == operation {
			return true
		}
	}
	return false
}
