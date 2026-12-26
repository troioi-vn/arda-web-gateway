package state

// Known #RESETMSG lines. Add the full lowercase line without final punctuation.
// A match records a warning when received. No clock or respawn is inferred.
var resetZones = map[string]string{
	// Seen in play and in hole.are and bree.are respectively.
	"комочки земли сыплются вам за шиворот": "Заброшенная нора",
	"издали слышен шум голосов":             "Брыль (включая ров)",

	// Reported in play, 24–25 December 2026.
	"вы услышали шорох в древесных кронах, будто злобные голоса смеются над вами":  "Древлепуща",
	"шорох маленьких ножек, скребущих пол, слышится из темного угла":               "Забытый приют",
	"где-то неподалеку залаяли собаки":                                             "Усадьба Мэггота",
	"холодный северо-восточный ветер доносит до вас грохот сходящих снежных лавин": "Ледяная пустошь",
	// Creatures were seen soon after it. The line itself comes before the reset.
	"какой-то шорох раздался невдалеке. может, разбойники идут?": "Разбойничье логово (Скрытая долина)",

	// Archived area files only. The current game may differ.
	"вы слышите, как где-то на озере бурлит вода":              "Морийское озеро (архив)",
	"приглушенный гул барабана доносится откуда-то из глубины": "Мория (архив)",
	"страшный гул разносится по лабиринту ходов":               "Глубины гор (архив)",
	"ветер завывает среди скал":                                "Маленькая долина (архив)",
}
