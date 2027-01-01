package migrate

// CronType 将旧版 DOCKER 任务类型细分为现有容器或临时容器任务。
func CronType(kind, container, image string) string {
	if kind == "DOCKER" {
		switch {
		case container != "":
			return "DOCKER_CTR"
		case image != "":
			return "DOCKER_TMP"
		}
	}
	return kind
}
