package store

// paginationCondition задаёт продолжение списка по курсору (дата, id):
// при равных датах порядок добирается по id, поэтому страницы не теряют
// и не дублируют письма при смене порядка дат.
func paginationCondition(alias string, beforeDate, beforeID int64) string {
	if beforeDate > 0 {
		return " AND (" + alias + ".msg_date < ? OR (" + alias + ".msg_date = ? AND " + alias + ".id < ?))"
	}
	return " AND " + alias + ".id < ?"
}

func paginationArgs(beforeDate, beforeID int64) []any {
	if beforeDate > 0 {
		return []any{beforeDate, beforeDate, beforeID}
	}
	return []any{beforeID}
}
