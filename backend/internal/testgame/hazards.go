// Package testgame provides synthetic observations shared by the writer and MCP tests.
package testgame

// HazardCase is the compatibility matrix, independent of the implementation.
// Option differs from Kind for a suspected injury. Overflow is the JSON key.
type HazardCase struct {
	Kind, Option, Text  string
	AdmitStop, ReadWake bool
	Overflow            string
}

// ItemBurst comes from the archive. Unlike the others, it counts at the prompt.
const ItemBurst = "ЗаплечнаЯ сумка замерзает и лопаетсЯ!"

func Hazards() []HazardCase {
	const alerts = "evicted_alerts"
	return []HazardCase{
		{"loot_full", "loot_full", "Вы не можете удержать липовый лапоть в руках, положите что-нибудь в сумку.", false, false, ""},
		{"in_water", "in_water", "Вы терЯете силы в борьбе с волнами!", true, false, "evicted_water"},
		{"swimming", "swimming", "Вы поплыли на юг.", true, false, "evicted_water"},
		{"blinded", "blinded", "Вы ослепли!", true, true, alerts},
		{"maybe_blinded", "blinded", "<92/100зд 50/60ма 60/70дв 10оп Снага:ранен> Удар в глаз снаги ранит вас!\n<92/100зд 50/60ма 60/70дв 10оп Кто-то>", true, true, alerts},
		{"sight_restored", "sight_restored", "Вы прозрели.", false, false, alerts},
		{"disarmed", "disarmed", "Волк выбил оружие у вас из рук!", true, true, alerts},
		{"effect_expired", "effect_expired", "Магический доспех, окружавший ваше тело, исчез.", true, true, "evicted_effect"},
		{"effect_expired", "effect_expired", "Ваша кожа перестала быть твердой, как камень.", true, true, alerts},
		{"effect_expired", "effect_expired", "Ваше тело отЯжелело...", true, true, alerts},
		{"fled", "fled", "Вы убегаете из битвы.", false, false, ""},
		{"xp_loss", "xp_loss", "Вы потерЯли 55 опыта!", false, false, alerts},
		{"forced_move", "forced_move", "Призрак призвал вас к себе!", false, false, alerts},
		{"flee_impossible", "flee_impossible", "Вам некуда бежать!", false, false, alerts},
		{"ranged_attack", "ranged_attack", "Острый шип прилетает с севера.\nСвоим ударом лучник ранит вас!", false, false, alerts},
		{"item_broken", "item_broken", ItemBurst, false, true, alerts},
		{"storage_full", "storage_full", "Кладовщик вынес лук из комнаты, бормоча о том, что не может хранить так много вещей.", false, false, alerts},
	}
}
