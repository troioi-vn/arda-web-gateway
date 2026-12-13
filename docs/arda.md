# Arda MUD: Game Knowledge Base

## Проверено в игре 13 декабря 2026 года

### Осмотр и справка

| Команда | Что увидели |
| --- | --- |
| `смотреть` | Повторяет название и описание комнаты, выходы, видимые предметы и персонажей. |
| `смотреть <направление>` | Даёт короткое описание за выходом. Персонаж остаётся на месте. Точное название соседней комнаты ещё нужно подтвердить посещением. |
| `смотреть <предмет>` | Может показать надпись с подсказкой, которой нет в общем описании. |
| `consider <моб>` | Отдельно сравнивает опыт и силу. Даже равный по этим оценкам противник может вынудить бежать. |
| `смотреть <моб>` | Показывает описание и текущее состояние противника. Ранения могут сохраняться после побега. |
| `справка начало` | Открывает указатель тем для новичка. После первого чтения приглашение сменилось на строку с параметрами персонажа. |
| `справка возврат` | Объясняет разницу между возвращением домой и выбором места возврата. На шестом уровне советует запастись свитком или выучить заклинание. |
| `справка законы`, `справка боты` | Показывают правила мира и ограничения автоматизации. Сверяйтесь с ними перед использованием помощников. |

### Развитие персонажа

- `очки` показывает накопленный опыт, личные параметры, деньги, практики и статистику. В `уровни` видны пороги и остаток опыта до повышения.
- В строке вида `<25/30зд 100/100ма 99/117дв 619оп>` число перед `оп` означает, сколько ещё нужно набрать. В бою перед `>` добавляются имя и состояние противника. Состояние «УМИРАЕТ» может длиться несколько раундов, противник ещё способен атаковать.
- `умения` даёт таблицу по уровням, включая будущие способности. `учить` без аргументов показывает доступные сейчас уроки и их стоимость. По `справка учить` первый урок открывает навык, который затем растёт с применением.
- `тренировать` без аргументов показывает запас тренировок. По `справка тренировать` одна тренировка повышает выбранное качество на единицу либо даёт пять практик.
- `eq` показывает надетые вещи, `эффекты` — действующие эффекты. В магазине сработала команда `купить куртка`, тогда как `купить куртку` продавец не понял.
- `отдохнуть` переводит персонажа в положение отдыха. По справке силы лучше восстанавливать у камина. Для продолжения пути есть команда `встать`.
- С 3-го уровня у человека открылась `стоянка` на 95% без урока. По `справка стоянка` раз в 6 часов можно развести огонь для освещения и восстановления сил. В помещениях и под водой это недоступно. Само умение ещё не применяли.
- По `справка опыт` опыт дают за урон, победу и улучшение навыка. За повторные победы над одним и тем же мобом награда убывает. При побеге и возврате из боя опыт снимают.

### Перерождение

По `справка перерождение` герой 50-го уровня может выбрать новый класс
и начать следующую жизнь со 2-го уровня. На каждое перерождение дают
9 единиц. Их можно потратить, например, на тренировку за 3 единицы
или сохранить умение прошлого класса за стоимость урока плюс единицу.
Бонусы к запасам здоровья, магии и движения действуют одну жизнь.
Базовая стоимость уровней растёт на 100 за каждое перерождение.
Команда `история` показывает прошлые жизни. Сами перерождение не проходили.

### Стили боя и позиции

По `справка стиль` и справке по каждому стилю для воина действуют следующие условия.

| Стиль | С уровня | Цена в практиках | Особенности |
| --- | ---: | ---: | --- |
| Уклонение | 2 | 3 | Минимум входящего урона, собственные атаки менее эффективны. |
| Защита | 2 | 2 | Снижаются получаемый урон и эффективность атак. |
| Обычный | 1 | 1 | Баланс. У нашего воина был активен ещё до урока. |
| Агрессивный | 1 | 2 | Атаки сильнее, уязвимость выше. |
| Безумие | 10 | 3 | Максимум урона в обе стороны. Нельзя убежать, осмотреться или выпить снадобье. |

В группе мобы в первую очередь выбирают того, кто дерётся в более агрессивном стиле.
Команда смены — `стиль <название>`. Для переключения стиль нужно знать.

По `справка позиция` столбец «Позиция» в `умения` задаёт минимальное условие.
Например, «бой (безумие)» допускает и обычный стиль. Проверили на `пнуть`.
Умение действует только в бою против текущего противника. Команду вводят без цели.
У воина урок стоит 6 практик, максимум владения — 85%, время применения — 2 секунды.

### Побег и потеря сознания

`трусость 12` включает попытки бегства при здоровье ниже 12. Они могут
занять несколько раундов. Значение видно в `очки`. По `справка трусость`
персонаж не убежит при нулевом движении, без сознания или в безумии.

При 0 HP мы наблюдали оглушение, при котором `возврат` не сработал.
По `справка стонать` персонаж без сознания может позвать на помощь командой
`стонать <сообщение>`. Полезно указать зону, комнату и оставшееся здоровье.
Этот канал слышен во всём мире тем, кто его включил. Саму команду не проверяли.

### Игра с помощником

По игровой справке игрок должен следить за персонажем и отвечать за его действия.
Запрещены сложные боты, автоматическое взаимодействие с другими персонажами и
поддержание активности в отсутствие игрока. Разрешены наблюдение без отправки
команд и заранее определённые алиасы, которые игрок запускает сам. Справка
отдельно не рассматривает MCP.

В нашем эксперименте игрок присутствует и задаёт цель исследования. Помощник
может сам осматривать мир через MCP в рамках этой цели, проверять результат
каждого действия и вести журнал. Это договорённость участников эксперимента.
Автопилот и фоновое управление персонажем в проект не входят.

Администрация просит не публиковать карты зон и списки предметов. Храните
личные маршруты в локальном каталоге `local-notes/`, исключённом из Git.
Различайте пройденные переходы, осмотренные направления и подсказки персонажей.

### Что важно для клиента

Русское приглашение может выглядеть как `<12/30зд 100/100ма 108/112дв 7200оп>`.
Это здоровье, мана, движение и **остаток опыта до следующего уровня**.
Проверили по `очки` и `уровни` — при 2000 накопленных очков и пороге 9200
приглашение показывало 7200. Во время боя после `оп` появляется имя противника
и описание его состояния. Нулевое здоровье может означать оглушение.
Для проверки исхода нужны сообщение о победе или счётчики `MKills` и `MDeaths`.

В этой сессии поле `state.prompt` осталось
пустым. Заголовок комнаты оканчивался точкой, и вместо него в `state.location`
попадали строки описания и справки. До исправления парсера сверяйте место и
параметры с текстом сервера. Сообщения мира могут приходить между командами.

## Historical notes

The sections below come from older Arda logs, FAQs and guides. They may describe
different character settings or earlier game behavior.

## 1. Lore & Setting
Arda MUD is deeply rooted in J.R.R. Tolkien’s Middle-earth universe. 
* **Locations Identified:** The game features well-known landmarks such as the town of Bree ("Брыль") and the iconic "Prancing Pony" tavern ("Таверна 'Гарцующий пони'"). Descriptions mention the layout, the surrounding high walls, and moats.
* **NPCs Referenced:** Barliman Butterbur ("Хозяин таверны Маслютик") greets players in the Prancing Pony.
* **Factions & Guilds:** Several player clans and alignments are prominent:
  * *Dark Brotherhood* ("Орден Темное Братство")
  * *Brotherhood of Ronins* ("Братство Ронинов")
  * *Councilors / Leaders* ("Советник", "Лидер")
  * *Illegals / Unaffiliated* ("Нелегальный")

## 2. Core Game Mechanics & System
* **Client & Connection:** Players connect via a standard Telnet protocol. While generic Telnet works, dedicated MUD clients are highly recommended for hotkeys and triggers. 
* **The "SMAUG 'Я' Artifact":** MUD output demonstrates an encoding quirk where lowercase 'я' is frequently rendered as a capital 'Я' (e.g., "поднимаетсЯ", "СветитсЯ", "длЯ"). 
* **Status prompt:** Older logs show `(802/802 619/619 304/304 11911196 |)`. Verify the last field against `уровни` before interpreting it. The current Russian prompt reports experience remaining.
* **Player Auras & States:** The game engine tags characters and objects with contextual flags before their names:
  * `(Белая Аура) / (СераЯ Аура) / (Красная Аура)` — indicates alignment/karma (White, Gray, Red).
  * `(В полете)` — Flying.
  * `(Плавает)` — Swimming.
  * `(Светится)` — Glowing / Light-emitting.
  * `(Волшебное)` — Magic item.
* **Equipment Slots:** Players have a detailed inventory system covering specific body parts: head, neck, body, fingers, arms, shoulders, legs, wrist, shield, wielded weapon, and held items.

## 3. Combat Mechanics
The combat system is dense with textual feedback detailing avoidance, parrying, and damage severity. 
* **Damage Text:** Text alerts indicate condition states: 
  * "абсолютно здоров" (perfectly healthy)
  * "имеет несколько царапин" (has a few scratches)
  * "серьезно поцарапан" (seriously scratched)
  * "слегка поранен" (lightly wounded)
* **Melee Combat:** Characters execute moves like parrying, dodging ("уклонились"), and sweeping strikes ("Сбивающий на землю удар").
* **Magic & Spells:** Magic spells display area-of-effect and targeted damage. Examples from the log include:
  * "Едкий фонтан" (Acid Fountain) — knocks targets back ("отбрасывает").
  * "Хоровод острых льдинок" (Dance of Sharp Ice) — an ice spell that grazes or scratches players.
  * "Стена огня" (Wall of Fire) — grazes opponents.

## 4. Rules of Conduct & Ethics ("Игровая этика")
This section establishes an unwritten code of honor enforced by the game’s community:
* **No Kill-Stealing (KS):** Do not steal kills. Intervening in someone else's fight without asking can ruin their quest progression or significantly reduce their XP gain. 
* **Ask Before Joining:** If you enter a room where another player is farming mobs, you must ask permission before attacking anything. Uninvited interference often leads to retaliation (including PK - Player Killing).
* **Respecting Corpses:** Looting another player's or their rightful kill's corpse without permission is heavily frowned upon. 
* **Spam & Begging:** Avoid spamming the chat and constantly begging higher-level players for experience ("паровозинг") or high-tier equipment.

## 5. Important Newbie Tips
* **Beware of Retaliation:** Interfering in fights can get you killed, even if you are marked as "peaceful" (e.g., higher-level players might summon an aggressive mob like a Beholder to bypass non-PK restrictions and execute you).
* **Auctions:** The game has a global auction system (e.g., "Аукцион: нарукавник ночи: выставляется первый раз за 351"), providing an economy for players to buy/trade rare loot. 
* **Environmental Interaction:** Pay attention to room descriptions. Darkness limits visibility entirely ("Темно хоть глаз выколи..."), making items like a Dwarven Lamp ("гномская лампа") essential.
