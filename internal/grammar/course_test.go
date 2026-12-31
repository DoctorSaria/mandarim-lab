package grammar

import (
	"testing"
)

func TestBuiltinCourseValidity(t *testing.T) {
	tracks := Tracks()
	if len(tracks) < 5 {
		t.Fatalf("esperava >= 5 trilhas, obtive %d", len(tracks))
	}
	lessons := BuiltinLessons()
	if len(lessons) < 20 {
		t.Fatalf("esperava >= 20 lições nativas, obtive %d", len(lessons))
	}

	seen := map[string]bool{}
	foundJia := false
	foundQilai := false
	for _, l := range lessons {
		if l.ID == "" || l.Title == "" || l.Summary == "" {
			t.Fatalf("lição com campos obrigatórios vazios: %+v", l)
		}
		if seen[l.ID] {
			t.Fatalf("ID duplicado: %s", l.ID)
		}
		seen[l.ID] = true
		if l.ID == "traps-jia" {
			foundJia = true
		}
		if l.ID == "comp-qilai" {
			foundQilai = true
		}
		if len(l.Examples) == 0 {
			t.Errorf("lição %s sem exemplos", l.ID)
		}
		for _, q := range l.Quiz {
			if q.Answer < 0 || q.Answer >= len(q.Options) {
				t.Errorf("quiz inválido em %s: answer=%d len=%d", l.ID, q.Answer, len(q.Options))
			}
		}
	}
	if !foundJia || !foundQilai {
		t.Fatalf("lições obrigatórias traps-jia (%v) e comp-qilai (%v) devem existir", foundJia, foundQilai)
	}
}

func TestMergeCourseAndFilter(t *testing.T) {
	custom := []Lesson{
		{
			ID:      "ai-1",
			Track:   "traps",
			Title:   "Diferença entre 看 e 见",
			Summary: "Explicação customizada",
			Source:  "tutor_ai",
		},
	}
	prog := map[string]Progress{
		"comp-qilai": {Status: "mastered", QuizPassed: true},
		"traps-jia":  {Status: "studying"},
	}

	cv := MergeCourse(custom, prog, "", "")
	if cv.MasteredCount != 1 || cv.StudyingCount != 1 || cv.CustomCount != 1 {
		t.Fatalf("contadores inesperados: %+v", cv)
	}

	filtered := MergeCourse(custom, prog, "", "家")
	if len(filtered.AllLessons) == 0 {
		t.Fatalf("busca por '家' deveria encontrar traps-jia")
	}

	aiOnly := MergeCourse(custom, prog, "ai", "")
	if len(aiOnly.AllLessons) != 1 || aiOnly.AllLessons[0].ID != "ai-1" {
		t.Fatalf("filtro 'ai' deveria retornar apenas a lição criada")
	}
}

func TestParseLessonBlocks(t *testing.T) {
	reply := `Aqui está a aula pedida:

:::lesson
{"title":"Uso de 就","track":"traps","hsk_level":2,"pattern":"Tempo + 就 + V","summary":"Marca algo cedo ou imediato.","examples":[{"zh":"他八点就来了。","pinyin":"Tā bā diǎn jiù lái le.","pt":"Ele chegou já às 8h."}],"quiz":[{"prompt":"Qual indica cedo?","options":["就","才"],"answer":0,"explain":"就 indica cedo."}]}
:::

Bons estudos!`

	lessons, cleaned := ParseLessonBlocks(reply)
	if len(lessons) != 1 {
		t.Fatalf("esperava 1 aula extraída, obtive %d", len(lessons))
	}
	if lessons[0].Title != "Uso de 就" || lessons[0].Track != "traps" {
		t.Errorf("aula extraída inesperada: %+v", lessons[0])
	}
	if cleaned == "" || len(cleaned) >= len(reply) {
		t.Errorf("texto limpo inesperado: %q", cleaned)
	}
}
