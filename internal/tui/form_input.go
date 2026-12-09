package tui

func (m *Model) editFormKey(key, text string) {
	f := m.form
	if f == nil || f.focus >= len(f.spec.fields) {
		return
	}
	field := f.spec.fields[f.focus]
	if field.checkbox || len(field.choices) > 0 {
		return
	}
	v, c := f.values[field.key], f.cursor(field.key)
	editLine(&v, &c, key, text, 8192)
	f.values[field.key] = v
	f.cursors[field.key] = c
}
