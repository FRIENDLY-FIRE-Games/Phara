// Package settings contains the common, pure settings schema. It does not read
// sessions, files, databases or networks. Callers must bind a verified actor and
// apply domain/security checks before persisting a validated proposal.
package settings

import (
	"encoding/json"
	"fmt"
)

const SchemaVersion = 1

type Scope string

const (
	User    Scope = "user"    // same verified server/account
	Device  Scope = "device"  // same verified server/account and local device
	Server  Scope = "server"  // administrator of this server
	Profile Scope = "profile" // identity API, not a preference
)

type Kind string

const (
	Boolean  Kind = "boolean"
	Integer  Kind = "integer"
	Choice   Kind = "choice"
	Text     Kind = "text"
	TimeZone Kind = "timezone"
	Weekdays Kind = "weekdays"
	Shortcut Kind = "shortcut"
)

type Danger string

const (
	Ordinary Danger = "ordinary"
	StepUp   Danger = "step-up"
)

// Field is a read-only descriptor, not authorization or an executable action.
// Profile fields are validated by the identity domain too. No password, secret,
// session token, credential, upload, path, arbitrary URL or script is a field.
type Field struct {
	ShortcutContext string          `json:"shortcutContext,omitempty"`
	ID              string          `json:"id"`
	Section         string          `json:"section"`
	Title           string          `json:"title"`
	Description     string          `json:"description"`
	Scope           Scope           `json:"scope"`
	Kind            Kind            `json:"kind"`
	Default         json.RawMessage `json:"default,omitempty"`
	Choices         []string        `json:"choices,omitempty"`
	Min             *int            `json:"min,omitempty"`
	Max             *int            `json:"max,omitempty"`
	Exportable      bool            `json:"exportable"`
	Policy          bool            `json:"policy"` // supports a server default/mandatory value
	Danger          Danger          `json:"danger"`
}

func raw(value any) json.RawMessage {
	out, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return out
}

func boolField(id, section, title, description string, scope Scope, value bool, portable, policy bool, danger Danger) Field {
	return Field{ID: id, Section: section, Title: title, Description: description, Scope: scope, Kind: Boolean, Default: raw(value), Exportable: portable, Policy: policy, Danger: danger}
}

func intField(id, section, title, description string, scope Scope, value, min, max int, portable, policy bool, danger Danger) Field {
	return Field{ID: id, Section: section, Title: title, Description: description, Scope: scope, Kind: Integer, Default: raw(value), Min: &min, Max: &max, Exportable: portable, Policy: policy, Danger: danger}
}

func enumField(id, section, title, description string, scope Scope, value string, choices []string, portable, policy bool, danger Danger) Field {
	return Field{ID: id, Section: section, Title: title, Description: description, Scope: scope, Kind: Choice, Default: raw(value), Choices: choices, Exportable: portable, Policy: policy, Danger: danger}
}

func profileText(id, title, description string, min, max int) Field {
	return Field{ID: id, Section: "profile", Title: title, Description: description, Scope: Profile, Kind: Text, Min: &min, Max: &max, Danger: Ordinary}
}

func shortcutField(id, title, context, defaultKey string) Field {
	return Field{ID: id, Section: "shortcuts", Title: title, Description: "Локальное сочетание известной команды; требуется проверка конфликтов при применении.", Scope: Device, Kind: Shortcut, Default: raw(defaultKey), Exportable: true, Danger: Ordinary, ShortcutContext: context}
}

func registry() []Field {
	// This is the planned typed vocabulary only. A descriptor does not imply
	// that a service, new locale, device, catalog, or policy has been activated.
	return []Field{
		profileText("profile.display-name", "Имя", "Отображаемое имя; авторство сохраняется по ID.", 1, 80),
		profileText("profile.handle", "Тег", "Уникальный тег; правила и коллизии проверяет существующий identity API.", 1, 32),
		profileText("profile.title", "Должность", "Рабочая должность.", 0, 100),
		profileText("profile.team", "Команда", "Описание команды в профиле, не роль или членство.", 0, 100),
		profileText("profile.bio", "О себе", "Описание профиля.", 0, 500),
		profileText("profile.status", "Статус", "Краткий текст текущего статуса.", 0, 100),
		enumField("profile.availability", "profile", "Доступность", "Ручной статус доступности, не фактическое присутствие или управление звонками.", Profile, "", []string{"", "available", "away", "busy", "offline"}, false, false, Ordinary),
		profileText("profile.work-email", "Рабочий email", "Рабочий контакт; identity API проверяет формат и видимость.", 0, 254),
		profileText("profile.work-phone", "Рабочий телефон", "Рабочий контакт, скрыт до явного согласия.", 0, 48),
		profileText("profile.work-messenger", "Рабочий мессенджер", "Текстовый рабочий контакт, не внешний запрос.", 0, 120),
		{ID: "profile.timezone", Section: "profile", Title: "Часовой пояс", Description: "IANA timezone профиля; единый источник с региональным разделом.", Scope: Profile, Kind: TimeZone, Danger: Ordinary},
		// Working contacts and visibility are identity-domain data; no portable
		// preference ever exports them, and defaults must not disclose contact values.
		boolField("profile.work-email-visible", "profile", "Показывать рабочий email", "Членам текущего сервера только с явного согласия.", Profile, false, false, false, Ordinary),
		boolField("profile.work-phone-visible", "profile", "Показывать рабочий телефон", "Членам текущего сервера только с явного согласия.", Profile, false, false, false, Ordinary),
		boolField("profile.work-messenger-visible", "profile", "Показывать рабочий мессенджер", "Членам текущего сервера только с явного согласия.", Profile, false, false, false, Ordinary),

		enumField("appearance.theme", "appearance", "Тема", "Цветовая тема интерфейса.", User, "dark", []string{"dark", "light", "system"}, true, true, Ordinary),
		enumField("appearance.density", "appearance", "Плотность", "Размер отступов и элементов.", User, "normal", []string{"compact", "normal", "comfortable"}, true, true, Ordinary),
		enumField("appearance.font-size", "appearance", "Размер текста", "Доступные пресеты шрифта.", User, "normal", []string{"small", "normal", "large", "extra-large"}, true, true, Ordinary),
		enumField("appearance.motion", "appearance", "Анимации", "Сокращение движения, можно следовать ОС.", User, "system", []string{"system", "reduced", "normal"}, true, true, Ordinary),
		enumField("appearance.accent", "appearance", "Акцент", "Палитра с проверкой контраста, не произвольный CSS.", User, "orange", []string{"orange", "blue", "green", "purple"}, true, true, Ordinary),

		boolField("notifications.workspace", "notifications", "Рабочее пространство", "События задач и документов; не влияет на доступ и протокол прочтения.", User, true, true, true, Ordinary),
		boolField("notifications.messenger", "notifications", "Мессенджер", "Уведомления новых сообщений; не изменяет членство.", User, true, true, true, Ordinary),
		boolField("notifications.tasks", "notifications", "Задачи", "Уведомления о задачах.", User, true, true, true, Ordinary),
		boolField("notifications.documents", "notifications", "Документы", "Уведомления о документах.", User, true, true, true, Ordinary),
		boolField("notifications.mentions", "notifications", "Упоминания", "Уведомления по упоминаниям.", User, true, true, true, Ordinary),
		boolField("notifications.direct", "notifications", "Личные сообщения", "Уведомления личных диалогов.", User, true, true, true, Ordinary),
		boolField("notifications.sound", "notifications", "Звук", "Предпочтение звука; разрешения и устройство остаются локальными.", User, true, true, true, Ordinary),
		boolField("notifications.push", "notifications", "Push", "Предпочтение push; получение требует отдельного разрешения ОС.", User, true, true, true, Ordinary),
		boolField("notifications.badges", "notifications", "Счётчики", "Показывать бейджи; скрытие не означает прочтение.", User, true, true, true, Ordinary),
		boolField("notifications.quiet-enabled", "notifications", "Тихие часы", "Приостановка обычных уведомлений по расписанию.", User, false, true, true, Ordinary),
		intField("notifications.quiet-start", "notifications", "Начало тихих часов", "Минута суток от 0 до 1439 в часовом поясе профиля.", User, 1320, 0, 1439, true, true, Ordinary),
		intField("notifications.quiet-end", "notifications", "Конец тихих часов", "Минута суток от 0 до 1439 в часовом поясе профиля.", User, 480, 0, 1439, true, true, Ordinary),
		{ID: "notifications.quiet-days", Section: "notifications", Title: "Дни тихих часов", Description: "Дни недели, с понедельника 1 по воскресенье 7.", Scope: User, Kind: Weekdays, Default: raw([]int{1, 2, 3, 4, 5, 6, 7}), Exportable: true, Policy: true, Danger: Ordinary},
		boolField("notifications.dnd", "notifications", "Не беспокоить", "Не отключает обязательные сообщения безопасности.", User, false, true, true, Ordinary),

		boolField("chat.enter-sends", "chat-voice", "Enter отправляет", "Shift+Enter добавляет строку.", User, true, true, true, Ordinary),
		boolField("voice.ring-enabled", "chat-voice", "Входящие вызовы", "Предпочтение существующего сервиса voice ring.", User, true, true, true, Ordinary),
		boolField("voice.dnd", "chat-voice", "Не беспокоить в звонках", "Предпочтение существующего messenger voice API.", User, false, true, true, Ordinary),
		// Device settings do not turn on capture. Raw device IDs, ignored users,
		// per-person gains and scoped notification overrides are not portable fields.
		boolField("voice.prefer-microphone", "chat-voice", "Последний выбор микрофона", "Только локальное предпочтение; не является разрешением на захват.", Device, false, false, false, Ordinary),
		intField("voice.output-volume", "chat-voice", "Громкость", "Локальный уровень воспроизведения от 0 до 100.", Device, 100, 0, 100, false, false, Ordinary),
		intField("files.cache-limit-mib", "files-cache", "Лимит кэша", "0 — автоматический бюджет платформы по cache manager (#120), иначе MiB; hard limits остаются на устройстве.", Device, 0, 0, 8192, false, false, Ordinary),
		boolField("files.ask-save", "files-cache", "Спрашивать место сохранения", "Локальное поведение поддерживаемой платформы, без пути в переносимых данных.", Device, true, true, false, Ordinary),
		// Only the currently shipped locale is allowed until another real bundle
		// and its translations exist. Other region/format presets are typed.
		enumField("region.language", "region", "Язык", "Доступная локализация интерфейса.", User, "ru", []string{"ru"}, true, true, Ordinary),
		enumField("region.time-format", "region", "Формат времени", "24- или 12-часовой формат, либо язык системы.", User, "system", []string{"system", "24h", "12h"}, true, true, Ordinary),
		enumField("region.date-format", "region", "Формат даты", "Локализованный порядок даты.", User, "system", []string{"system", "dmy", "mdy", "ymd"}, true, true, Ordinary),
		shortcutField("shortcuts.workspace.search", "Поиск пространства", "workspace-outside-editor", "Mod+K"),
		shortcutField("shortcuts.messenger.search", "Поиск сообщений", "messenger", "Mod+F"),
		shortcutField("shortcuts.document.link", "Вставить ссылку", "document-editor", "Mod+K"),
		shortcutField("shortcuts.document.child-page", "Дочерняя страница", "document-editor", "Mod+Alt+N"),

		// Existing runtime constraints and feature gates are not modified merely
		// because these values are structurally valid. Domain guards are required.
		intField("auth.remember-days", "auth-security", "Срок запоминания входа", "Действующая политика срока remember-me (дни).", Server, 30, 1, 365, false, false, StepUp),
		boolField("auth.registration-enabled", "auth-security", "Регистрация", "Глобальная политика регистрации; домены и приглашения отдельные операции.", Server, false, false, false, StepUp),
		boolField("auth.mfa-required", "auth-security", "Требовать MFA", "Изменение требует проверки активных сессий и безопасного перехода.", Server, false, false, false, StepUp),
		enumField("workspace.default-task-layout", "workspace", "Начальный вид задач", "Default для наследующих рабочих видов, не замена сохранённых раскладок.", Server, "board", []string{"board", "table"}, false, false, Ordinary),
		enumField("messenger.default-channel-visibility", "messenger", "Видимость нового канала", "Default для явного создания, не меняет существующие каналы.", Server, "public", []string{"public", "private"}, false, false, Ordinary),
		boolField("workspace.tasks-enabled", "workspace", "Задачи", "Глобальная возможность модуля; не меняет отдельные схемы досок.", Server, true, false, false, StepUp),
		boolField("messenger.voice-enabled", "messenger", "Голосовая связь", "Не снимает требования фактической готовности SFU и утверждённых media gates.", Server, false, false, false, StepUp),
		intField("storage.reserve-mib", "storage", "Минимальный резерв", "Физический защитный минимум; нельзя ослабить существующий reserve guard.", Server, 1024, 1024, 1048576, false, false, StepUp),
		intField("audit.retention-days", "audit", "Хранение аудита", "Сокращение хранения требует preview последствий и отдельного подтверждения.", Server, 90, 30, 365, false, false, StepUp),
	}
}

var fieldList = registry()
var fields = loadRegistry(fieldList)

func loadRegistry(all []Field) map[string]Field {
	index := make(map[string]Field, len(all))
	for _, field := range all {
		_, duplicate := index[field.ID]
		if duplicate || field.ID == "" || field.Section == "" || field.Title == "" || field.Description == "" ||
			(field.Exportable && field.Scope != User && field.Scope != Device) ||
			(field.Policy && field.Scope != User) ||
			(field.Kind == Shortcut && (field.Scope != Device || field.ShortcutContext == "")) ||
			(field.Danger != Ordinary && field.Danger != StepUp) {
			panic("invalid settings schema: " + field.ID)
		}
		if len(field.Default) != 0 {
			if _, err := validate(field, field.Default); err != nil {
				panic(fmt.Sprintf("invalid settings default: %s", field.ID))
			}
		} else if field.Scope != Profile {
			panic("missing settings default: " + field.ID)
		}
		index[field.ID] = field
	}
	return index
}

func copyField(field Field) Field {
	field.Default = clone(field.Default)
	field.Choices = append([]string(nil), field.Choices...)
	if field.Min != nil {
		value := *field.Min
		field.Min = &value
	}
	if field.Max != nil {
		value := *field.Max
		field.Max = &value
	}
	return field
}

func Lookup(id string) (Field, bool) {
	field, ok := fields[id]
	return copyField(field), ok
}

// Fields returns a fresh immutable-by-convention list in declared UI order.
// The caller cannot mutate the canonical registry through slices, raw JSON or pointers.
func Fields(scope Scope) []Field {
	result := make([]Field, 0)
	for _, field := range fieldList {
		if field.Scope == scope {
			result = append(result, copyField(field))
		}
	}
	return result
}

// Actor is created from trusted session state by a future authenticated caller,
// never decoded from an incoming settings request.
type Actor struct {
	Verified     bool
	ServerAdmin  bool
	SpaceManager bool
}

func (actor Actor) Allows(scope Scope) bool {
	if !actor.Verified {
		return false
	}
	switch scope {
	case User, Device, Profile:
		return true
	case Server:
		return actor.ServerAdmin
	default:
		return false
	}
}

func (actor Actor) CanOpenConsole() bool { return actor.Allows(Server) }

// VisibleFields is the future read-only descriptor boundary. Static field metadata is not authority, but clients must not receive console descriptors without a verified server-admin session.
func VisibleFields(actor Actor, scope Scope) ([]Field, error) {
	if !actor.Allows(scope) {
		return nil, ErrUnauthorized
	}
	return Fields(scope), nil
}
