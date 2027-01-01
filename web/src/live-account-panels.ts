// One trusted static template for the existing profile and local settings
// forms, used by workspace and messenger. User data is never interpolated.
const panelMarkup = `<section id="profile-view" class="standalone-view personal-view" hidden>
              <div class="view-heading"><div><h1>Профиль</h1></div></div>
              <section class="surface profile-card" aria-label="Ваш профиль">
                <div class="profile-card-identity"><span id="profile-avatar" class="avatar profile-avatar" aria-hidden="true"></span><div><h2 id="profile-display-name"></h2><p id="profile-handle" class="muted"></p><span id="profile-email" hidden></span></div></div>
                <dl class="profile-details"><div><dt>Электронная почта</dt><dd id="profile-email-detail"></dd></div><div><dt>Роль</dt><dd id="profile-role"></dd></div></dl>
                <p id="profile-unavailable" class="muted" role="status" hidden></p>
                <div id="profile-editing" hidden>
                  <form id="profile-identity-form">
                    <label>Отображаемое имя <input name="displayName" maxlength="160" required autocomplete="nickname"></label>
                    <label>Тег (@) <input name="handle" maxlength="33" required autocomplete="off" spellcheck="false" autocapitalize="none" aria-describedby="profile-handle-hint"></label>
                    <p id="profile-handle-hint" class="muted">Уникальный тег для упоминаний. Используйте латинские буквы, цифры, точку, дефис и подчёркивание.</p>
                    <button type="submit">Сохранить профиль</button>
                  </form>
                  <form id="profile-avatar-form">
                    <label>Аватарка <input type="file" accept="image/png,image/jpeg" required></label>
                    <img id="profile-avatar-preview" alt="Предварительный просмотр обрезки" hidden>
                    <p class="muted">PNG или JPEG до 5 МБ. Изображение обрезается по центру.</p>
                    <div class="action-row"><button type="submit">Сохранить аватарку</button><button type="button" id="profile-avatar-delete" class="button-quiet" hidden>Удалить аватарку</button></div>
                  </form>
                  <p id="profile-edit-status" role="status" class="feedback"></p>
                  <button type="button" id="profile-reload" class="button-quiet">Обновить данные профиля</button>
                </div>
              </section>
            </section>
<section id="appearance-view" class="standalone-view personal-view" hidden>
              <div class="view-heading"><div><h1>Внешний вид</h1></div></div>
              <section class="surface">
                <h2>Цветовая тема</h2>
                <p class="muted">Выбор сохраняется на этом устройстве для вашего аккаунта.</p>
                <fieldset class="theme-options" aria-label="Цветовая тема">
                  <label class="theme-option"><input type="radio" name="theme" value="dark" checked><span class="theme-preview theme-preview-dark" aria-hidden="true"><i></i><i></i><i></i></span><strong>Тёмная</strong></label>
                  <label class="theme-option"><input type="radio" name="theme" value="light"><span class="theme-preview theme-preview-light" aria-hidden="true"><i></i><i></i><i></i></span><strong>Светлая</strong></label>
                  <label class="theme-option"><input type="radio" name="theme" value="system"><span class="theme-preview theme-preview-system" aria-hidden="true"><i></i><i></i><i></i></span><strong>Как в системе</strong></label>
                </fieldset>
                <p id="appearance-status" role="status" class="muted"></p><button id="appearance-reset" type="button" class="button-quiet" disabled>Сбросить тему</button>
              </section><section class="surface" aria-label="Анимации"><h2>Анимации</h2>
                <label data-settings-search-description="Сократить декоративные переходы и плавную прокрутку"><input id="motion-reduced" type="checkbox" disabled> Уменьшать анимации на этом устройстве</label>
                <p class="muted">Системная настройка уменьшения движения всегда учитывается. Загрузка, прогресс и действия остаются доступны.</p>
                <p id="motion-effective" class="muted"></p><p id="motion-status" role="status" class="muted"></p><button id="motion-reset" type="button" class="button-quiet" disabled>Сбросить настройку анимаций</button>
              </section><section class="surface" aria-label="Размер основного текста"><h2>Размер основного текста</h2>
                <label data-settings-search-description="Размер текста документов, описаний задач, комментариев и сообщений">Размер текста в содержимом<select id="content-text-size" disabled><option value="normal">Обычный (100%)</option><option value="large">Крупный (115%)</option><option value="extra-large">Очень крупный (130%)</option></select></label>
                <p class="muted">Изменяет основной текст в документах, описаниях задач, комментариях и чате. Заголовки, кнопки и панели остаются прежними. Масштаб системы и браузера не меняется.</p>
                <p id="content-text-status" role="status" class="muted"></p><button id="content-text-reset" type="button" class="button-quiet" disabled>Сбросить размер текста</button>
              </section><section class="surface" aria-label="Акцентный цвет"><h2>Акцентный цвет</h2>
                <label data-settings-search-description="Цвет ссылок, выделения и основных кнопок">Цвет интерфейса<select id="accent-color" disabled><option value="orange">Оранжевый (Phara)</option><option value="blue">Синий</option><option value="teal">Бирюзовый</option><option value="violet">Фиолетовый</option></select></label>
                <p class="muted">Цвет ссылок, выделения и основных кнопок в рабочих пространствах и мессенджере. Логотип, системные цвета и панель приложения не меняются. Только на этом устройстве.</p>
                <p id="accent-status" role="status" class="muted"></p><button id="accent-reset" type="button" class="button-quiet" disabled>Сбросить акцентный цвет</button>
              </section><section class="surface" aria-label="Плотность списков"><h2>Плотность списков</h2>
                <label data-settings-search-description="Вертикальные отступы списка задач и сообщений">Плотность на широком экране<select id="list-density" disabled><option value="comfortable">Обычная</option><option value="compact">Компактная</option></select></label>
                <p class="muted">Уменьшает вертикальные отступы в списке задач и сообщениях, а также между категориями каналов. Только на широком экране с мышью. Мобильное и сенсорное управление, дерево документов, доска и размеры кнопок не меняются.</p>
                <p id="density-status" role="status" class="muted"></p><button id="density-reset" type="button" class="button-quiet" disabled>Сбросить плотность</button>
              </section><section class="surface" id="native-tab-width-section" hidden><h2>Ширина верхних вкладок</h2><label>Предпочтительная ширина: <output id="native-tab-width-value" for="native-tab-width">120</output><input id="native-tab-width" type="range" min="100" max="240" step="1" value="120" disabled></label><p class="muted">Все верхние вкладки одинаковой ширины; при нехватке места уменьшаются вместе и затем прокручиваются. Только для этого аккаунта на этом устройстве, отдельно от переноса оформления.</p><button id="native-tab-width-reset" type="button" class="button-quiet" disabled>Сбросить ширину вкладок</button><p id="native-tab-width-status" role="status" class="muted"></p></section><section class="surface" id="panel-layout-reset-section" hidden><h2>Размеры панелей</h2><p id="panel-layout-reset-description" class="muted"></p><button id="panel-layout-reset" type="button" class="button-quiet" disabled>Сбросить размеры панелей</button><p id="panel-layout-reset-status" role="status" class="muted"></p><h3>Перенос размеров панелей</h3><p class="muted">Только предпочтительные размеры панелей этого модуля на устройстве. Текущие размеры ограничены доступным местом на экране. Данные профиля, открытые страницы и содержимое не включаются.</p><button id="panel-layout-export" type="button" class="button-quiet" disabled>Показать JSON размеров для копирования</button><div id="panel-layout-export-result" hidden><label>Экспорт размеров<textarea id="panel-layout-export-text" readonly rows="7" spellcheck="false"></textarea></label></div><label data-settings-search-description="Импорт и экспорт размеров панелей текущего модуля">Вставьте JSON размеров<textarea id="panel-layout-import-text" rows="6" maxlength="512" spellcheck="false" disabled></textarea></label><button id="panel-layout-preview" type="button" class="button-quiet" disabled>Проверить размеры</button><div id="panel-layout-import-plan" hidden><p id="panel-layout-import-comparison"></p><div class="action-row"><button id="panel-layout-apply" type="button" disabled>Применить размеры</button><button id="panel-layout-cancel" type="button" class="button-quiet">Отмена</button></div></div><p id="panel-layout-transfer-status" role="status" class="muted"></p></section><section class="surface" aria-label="Перенос внешнего вида">
                <h2>Перенос внешнего вида</h2><p class="muted">Только пять сохранённых настроек внешнего вида на этом устройстве. Профиль, данные аккаунта, системные настройки ОС и другие сведения не включаются.</p>
                <button id="appearance-export" type="button" class="button-quiet" disabled>Показать JSON для копирования</button>
                <div id="appearance-export-result" hidden><label>Экспорт внешнего вида<textarea id="appearance-export-text" readonly rows="8" spellcheck="false"></textarea></label><button id="appearance-download" type="button" class="button-quiet" hidden>Скачать JSON</button></div>
                <label data-settings-search-description="Импорт и экспорт внешнего вида">Вставьте JSON внешнего вида<textarea id="appearance-import-text" rows="6" maxlength="1024" spellcheck="false" disabled></textarea></label><button id="appearance-preview" type="button" class="button-quiet" disabled>Проверить и показать изменения</button>
                <div id="appearance-import-plan" hidden><p>Проверьте сравнение и примените каждую настройку отдельно. Общего применения нет. Закрытие просмотра не отменяет уже подтверждённые изменения.</p><ul id="appearance-import-rows"></ul><button id="appearance-import-cancel" type="button" class="button-quiet">Закрыть просмотр</button></div>
                <p id="appearance-portable-status" role="status" class="muted"></p>
              </section><section class="surface" aria-label="Сброс оформления"><h2>Сброс оформления</h2><p class="muted">Восстановить тему, анимации, размер текста, акцентный цвет и плотность списков по умолчанию на этом устройстве. Системное сокращение анимации, размеры панелей, профиль и другие настройки не изменятся.</p><button id="appearance-reset-section" type="button" class="button-quiet" data-settings-search-reference data-settings-search-title="Сброс оформления" data-settings-search-description="Восстановить пять основных настроек внешнего вида по умолчанию" disabled>Сбросить оформление</button><p id="appearance-reset-section-status" role="status" class="muted"></p></section>
            </section>
<section id="shortcuts-view" class="standalone-view personal-view" hidden>
  <div class="view-heading"><div><h1>Горячие клавиши</h1></div></div>
  <section class="surface">
    <p class="muted">Сочетания действуют только в приложении на этом устройстве для текущего аккаунта и сервера. Выберите доступную комбинацию; системные и занятые редактором клавиши не переназначаются.</p>
    <div id="device-shortcut-fields"></div>
    <p id="device-shortcut-status" role="status" class="muted"></p>
    <button id="device-shortcut-reset" type="button" class="button-quiet" disabled>Сбросить сочетания</button>
    <details id="shortcut-portable"><summary>Перенос горячих клавиш</summary><p class="muted">Только четыре текущих сочетания клавиш. Идентификаторы аккаунта, данные профиля, история и другие настройки не включаются.</p>
      <button id="shortcut-export" type="button" class="button-quiet" disabled>Показать JSON для копирования</button>
      <div id="shortcut-export-result" hidden><label>Экспорт горячих клавиш<textarea id="shortcut-export-text" readonly rows="8" spellcheck="false"></textarea></label><button id="shortcut-download" type="button" class="button-quiet" hidden>Скачать JSON</button></div>
      <label data-settings-search-description="Импорт и экспорт горячих клавиш">Вставьте JSON горячих клавиш<textarea id="shortcut-import-text" rows="6" maxlength="2048" spellcheck="false" disabled></textarea></label><button id="shortcut-preview" type="button" class="button-quiet" disabled>Проверить и показать изменения</button>
      <div id="shortcut-import-plan" hidden><p>Будут заменены только перечисленные сочетания на этом устройстве в текущем аккаунте.</p><ul id="shortcut-import-changes"></ul><div class="action-row"><button id="shortcut-apply" type="button" disabled>Применить сочетания</button><button id="shortcut-cancel" type="button" class="button-quiet">Отмена</button></div></div><p id="shortcut-portable-status" role="status" class="muted"></p>
    </details>
  </section>
  <section id="shortcut-reference" class="surface" aria-label="Другие сочетания клавиш">
    <h2>Другие сочетания клавиш</h2><p class="muted">Справочник фиксированных сочетаний. Они работают только в указанных областях и не входят в переносимые настройки.</p>
    <dl class="shortcut-reference">
      <div id="shortcut-ref-settings-search" tabindex="-1" data-settings-search-reference data-settings-search-title="Поиск в открытых настройках" data-settings-search-description="Перейти к строке поиска в открытых личных настройках."><dt>Поиск в открытых настройках</dt><dd><kbd>Ctrl / Cmd + F</kbd><small class="muted">Перейти к строке поиска в открытых личных настройках.</small></dd></div>
      <div id="shortcut-ref-settings-results" tabindex="-1" data-settings-search-reference data-settings-search-title="Навигация по результатам поиска" data-settings-search-description="В поиске настроек: выбрать результат стрелками, открыть Enter; Esc очищает поиск."><dt>Навигация по результатам поиска</dt><dd><kbd>↑ / ↓, Enter, Esc</kbd><small class="muted">В поиске настроек: выбрать результат стрелками, открыть Enter; Esc очищает поиск.</small></dd></div>
      <div id="shortcut-ref-task-tab-move" tabindex="-1" data-settings-search-reference data-settings-search-title="Перемещение вкладки задач" data-settings-search-description="Когда вкладка задач в фокусе: переместить её в списке вкладок."><dt>Перемещение вкладки задач</dt><dd><kbd>Alt + ← / →</kbd><small class="muted">Когда вкладка задач в фокусе: переместить её в списке вкладок.</small></dd></div>
      <div id="shortcut-ref-task-tab-close" tabindex="-1" data-settings-search-reference data-settings-search-title="Закрытие вкладки задач" data-settings-search-description="Когда вкладка задач в фокусе: скрыть её; последнюю доступную вкладку закрыть нельзя."><dt>Закрытие вкладки задач</dt><dd><kbd>Delete</kbd><small class="muted">Когда вкладка задач в фокусе: скрыть её; последнюю доступную вкладку закрыть нельзя.</small></dd></div>
      <div id="shortcut-ref-workspace-sidebar" tabindex="-1" data-settings-search-reference data-settings-search-title="Размер боковой панели пространства" data-settings-search-description="На широком экране, когда разделитель развёрнутой боковой панели в фокусе: стрелки изменяют ширину, Shift увеличивает шаг, Home / End — минимальная / максимальная ширина."><dt>Размер боковой панели пространства</dt><dd><kbd>← / →, Shift + ← / →, Home / End</kbd><small class="muted">На широком экране, когда разделитель развёрнутой боковой панели в фокусе: стрелки изменяют ширину, Shift увеличивает шаг, Home / End — минимальная / максимальная ширина.</small></dd></div>
      <div id="shortcut-ref-task-split" tabindex="-1" data-settings-search-reference data-settings-search-title="Размер разделённых панелей задач" data-settings-search-description="Когда разделитель панелей задач в фокусе: стрелки по соответствующей оси изменяют размер."><dt>Размер разделённых панелей задач</dt><dd><kbd>← / → или ↑ / ↓</kbd><small class="muted">Когда разделитель панелей задач в фокусе: стрелки по соответствующей оси изменяют размер.</small></dd></div>
      <div id="shortcut-ref-messenger-pane" tabindex="-1" data-settings-search-reference data-settings-search-title="Размер боковых панелей мессенджера" data-settings-search-description="Когда видимый разделитель боковой панели канала или списка каналов в фокусе: стрелки изменяют ширину, Shift увеличивает шаг, Home / End — минимум / максимум."><dt>Размер боковых панелей мессенджера</dt><dd><kbd>← / →, Shift + ← / →, Home / End</kbd><small class="muted">Когда видимый разделитель боковой панели канала или списка каналов в фокусе: стрелки изменяют ширину, Shift увеличивает шаг, Home / End — минимум / максимум.</small></dd></div>
      <div id="shortcut-ref-message-send" tabindex="-1" data-settings-search-reference data-settings-search-title="Отправка сообщения" data-settings-search-description="В поле ввода сообщения; обычный Enter зависит от настройки чата и контекста редактирования."><dt>Отправка сообщения</dt><dd><kbd>Ctrl / Cmd + Enter</kbd><small class="muted">В поле ввода сообщения; обычный Enter зависит от настройки чата и контекста редактирования.</small></dd></div>
      <div id="shortcut-ref-editor-help" tabindex="-1" data-settings-search-reference data-settings-search-title="Справочник форматирования" data-settings-search-description="В редактируемом документе, описании или комментарии задачи: открыть существующую справку Markdown и сочетаний редактора."><dt>Справочник форматирования</dt><dd><kbd>Ctrl / Cmd + Shift + /</kbd><small class="muted">В редактируемом документе, описании или комментарии задачи: открыть существующую справку Markdown и сочетаний редактора.</small></dd></div>
    </dl>
  </section>
</section>
<section id="voice-preferences-view" class="standalone-view personal-view" hidden>
  <div class="view-heading"><div><h1>Уведомления</h1></div></div>
  <section class="surface" aria-label="Уведомления командного пространства">
    <h2>Уведомления командного пространства</h2>
    <label data-settings-search-description="Фильтр непрочитанных при открытии списка задач и документов"><input id="workspace-inbox-unread-default" type="checkbox" disabled> При открытии показывать только непрочитанные</label>
    <p class="muted">На этом устройстве при следующем открытии списка уведомлений командного пространства, включая выпадающее окно. Ручной фильтр в открытом списке, доставка, счётчик и сообщения мессенджера не меняются.</p>
    <p id="workspace-inbox-default-status" role="status" class="muted"></p><button id="workspace-inbox-default-reset" type="button" class="button-quiet" disabled>Сбросить фильтр по умолчанию</button>
  </section>
  <section class="surface" aria-label="Счётчики непрочитанных">
    <h2>Счётчики непрочитанных</h2>
    <label data-settings-search-description="Числовые бейджи уведомлений пространства и каналов мессенджера"><input id="notification-badges-visible" type="checkbox" checked disabled> Показывать числовые счётчики</label>
    <p class="muted">Только на этом устройстве: скрывает числовые бейджи, не отмечая уведомления и сообщения прочитанными. Доставка, входящие вызовы и доступность счётчика для программы чтения с экрана не меняются.</p>
    <p id="notification-badges-status" role="status" class="muted"></p><button id="notification-badges-reset" type="button" class="button-quiet" disabled>Сбросить отображение счётчиков</button>
  </section>
  <section class="surface"><h2>Вызовы и сигналы</h2>
    <p class="muted">Настройки входящих вызовов синхронизируются на этом сервере. Они не отключают микрофон, звук разговора или уведомления о сообщениях.</p>
    <label data-settings-search-description="Входящие голосовые сигналы"><input id="voice-ring-enabled" type="checkbox" disabled> Принимать вызовы</label>
    <label data-settings-search-description="Отключить сигналы голосовых вызовов"><input id="voice-ring-dnd" type="checkbox" disabled> Не беспокоить (вызовы)</label>
    <p id="voice-preferences-status" role="status" class="muted"></p>
    <div class="action-row"><button id="voice-preferences-reset" type="button" class="button-quiet" disabled>Сбросить эти настройки</button><button id="voice-preferences-reload" type="button" class="button-quiet">Обновить</button></div>
    <p class="muted">Сброс общих флагов не меняет персональные исключения. Добавлять исключения можно в настройках голосового канала.</p>
    <h3>Персональные исключения звонков</h3><p id="voice-exclusion-count" role="status" class="muted"></p>
    <button id="voice-exclusion-reset" type="button" class="button-quiet" disabled>Снять все персональные исключения</button>
    <div id="voice-exclusion-confirmation" role="group" aria-label="Подтверждение снятия персональных исключений" hidden><p id="voice-exclusion-confirmation-text"></p><div class="action-row"><button id="voice-exclusion-confirm" type="button" disabled>Подтвердить снятие</button><button id="voice-exclusion-cancel" type="button" class="button-quiet">Отмена</button></div></div>
  </section>
</section>
<section id="security-view" class="standalone-view personal-view" hidden>
  <div class="view-heading"><div><h1>Подключения CLI</h1></div></div>
  <section class="surface">
    <h2>Текущий сеанс</h2><p class="muted">Срок действия текущего входа на этом сервере, подтверждённый при проверке. Сеанс может завершиться раньше, а другие сеансы здесь не перечисляются.</p><dl id="current-session-details" hidden><dt>Действует до</dt><dd><time id="current-session-expiry"></time></dd><dt>Проверено</dt><dd><time id="current-session-asof"></time></dd></dl><button id="current-session-refresh" type="button" class="button-quiet" disabled>Проверить срок сеанса</button><p id="current-session-status" role="status" class="muted"></p>
  </section><section class="surface">
                  <form id="cli-native-link" hidden>
                    <label>Ссылка из команды phara login --no-browser на этом компьютере
                      <input name="link" type="password" maxlength="2048" autocomplete="off" required>
                    </label>
                    <button type="submit">Проверить ссылку CLI</button>
                  </form>
                  <section id="cli-approval" aria-labelledby="cli-approval-title" hidden>
                    <h2 id="cli-approval-title">Подключение CLI</h2>
                    <p>Разрешить этому подключению работать с документами от вашего имени?</p>
                    <button id="cli-approve" type="button">Подтвердить подключение CLI</button>
                    <button id="cli-native-callback" type="button" hidden>Открыть локальное подтверждение CLI</button>
                    <button id="cli-decline" type="button">Отмена</button>
                    <p id="cli-approval-status" role="status"></p>
                  </section>
    <details id="cli-connections">
      <summary>Подключения CLI</summary>
      <p class="muted">Активные подключения CLI и внешних инструментов от имени вашего аккаунта на этом сервере. Отзыв отключает выбранное подключение; для продолжения работы потребуется новый вход в CLI. Сеанс приложения останется активен.</p>
      <button id="cli-connections-refresh" type="button" class="button-quiet">Обновить список</button>
      <p id="cli-connections-status" role="status" class="muted"></p>
      <ul id="cli-connection-list"></ul>
    </details>
  </section>
</section>
<section id="call-devices-view" class="standalone-view personal-view" hidden><div class="view-heading"><div><h1>Устройства звонка</h1></div></div><section class="surface">
 <button id="call-devices-refresh" type="button" class="button-quiet" disabled>Показать устройства</button><p id="call-devices-status" role="status" class="muted"></p>
 <div id="call-device-controls" hidden><label data-settings-search-description="Микрофон текущего звонка">Микрофон<select id="call-device-microphone" disabled></select></label><label>Выход звука<select id="call-device-speaker" disabled></select></label></div>
 </section></section>
<section id="chat-preferences-view" class="standalone-view personal-view" hidden>
 <div class="view-heading"><div><h1>Отправка сообщений</h1></div></div><section class="surface">
  <label data-settings-search-description="Отправка сообщения клавишей Enter или перенос строки"><input id="chat-enter-send" type="checkbox" disabled> Enter отправляет сообщение</label>
  <p class="muted">Ctrl+Enter (Cmd+Enter на Mac) всегда отправляет. В списках и блоках кода Enter сохраняет обычное поведение при редактировании.</p>
  <p id="chat-enter-status" role="status" class="muted"></p><button id="chat-enter-reset" type="button" class="button-quiet" disabled>Сбросить настройку</button>
 </section></section>
<section id="cache-view" class="standalone-view personal-view" hidden><div class="view-heading"><div><h1>Файлы и кэш</h1></div></div><section class="surface"><h2 id="navigation-cache-title" tabindex="-1" data-settings-search-reference data-settings-search-title="Временная память переходов" data-settings-search-description="Очистка временных маршрутов между пространствами текущей вкладки">Временная память переходов</h2><p id="navigation-cache-description" class="muted">В текущей вкладке командного пространства запоминаются ранее открытые разделы. Здесь можно очистить только временные маршруты других пространств. Текущая страница, черновики, размеры панелей, сохранённый маршрут запуска и данные на сервере останутся без изменений.</p><div id="navigation-cache-actions" hidden><dl class="profile-details"><div><dt id="navigation-cache-label">Запомненные другие пространства</dt><dd id="navigation-cache-count" role="status"></dd></div></dl><div class="action-row"><button id="navigation-cache-refresh" type="button" class="button-quiet" disabled>Обновить количество</button><button id="navigation-cache-clear" type="button" class="button-quiet" data-settings-search-reference data-settings-search-title="Очистить временные маршруты" data-settings-search-description="Очистка памяти переходов между пространствами текущей вкладки" disabled>Очистить временные маршруты</button></div><p id="navigation-cache-status" role="status" class="muted"></p></div><p id="navigation-cache-unavailable" class="muted" hidden>В мессенджере нет этой памяти переходов. Управление доступно в командном пространстве, в той вкладке, где вы переходили между пространствами.</p></section><section class="surface"><h2>Файлы и загрузки</h2><p class="muted">Этот раздел пока не управляет дисковым кэшем вложений, сообщений, документов или установщика. Очистка данных браузера, устройства и рабочих файлов здесь не выполняется.</p></section></section>
<section id="updates-view" class="standalone-view personal-view" hidden><div class="view-heading"><div><h1>Приложения и обновления</h1></div></div><section id="client-updates" class="surface" hidden>
                  <p class="muted">В приложении установка проверяет подписанный пакет; в браузере доступны только опубликованные установщики.</p>
                  <p id="client-update-status" role="status"></p>
                  <div id="client-update-progress" class="client-update-progress" hidden>
                    <progress aria-label="Ход обновления"></progress><span></span>
                  </div>
                  <div id="client-installers"></div>
                  <div class="client-update-actions">
                    <button id="client-check-updates" type="button" hidden>Проверить обновления</button>
                    <button id="client-install-update" type="button" hidden>Обновить</button>
                    <button id="client-restore-cache" type="button" hidden>Восстановить кеш из установщика</button>
                  </div>
                  <p id="client-restore-help" class="muted" hidden>Выберите сохранённый Phara-Setup.exe от текущей версии. Если сервер уже предлагает новую версию, понадобится latest.json из того же релиза. Файл не будет запущен или удалён.</p>
                </section></section>`;
const noticeMarkup = `<aside id="client-update-notice" aria-label="Обновление Phara" hidden>
          <strong>Доступно обновление Phara</strong>
          <p id="client-update-versions" aria-live="polite"></p>
          <p id="client-update-notice-status" role="status"></p>
          <div id="client-update-notice-progress" class="client-update-progress" hidden>
            <progress aria-label="Ход обновления"></progress><span></span>
          </div>
          <div class="client-update-actions">
            <button id="client-update-now" type="button">Обновить</button>
            <button id="client-update-later" type="button" class="button-quiet">Позже</button>
          </div>
        </aside>`;
export type AccountPanel = "profile"|"appearance"|"shortcuts"|"voice"|"security"|"updates"|"chat"|"devices"|"cache";
export function installLiveAccountPanels(){
 const template=document.createElement("template");template.innerHTML=panelMarkup;
 const profile=template.content.querySelector<HTMLElement>("#profile-view")!,appearance=template.content.querySelector<HTMLElement>("#appearance-view")!,shortcuts=template.content.querySelector<HTMLElement>("#shortcuts-view")!,voice=template.content.querySelector<HTMLElement>("#voice-preferences-view")!,security=template.content.querySelector<HTMLElement>("#security-view")!,updates=template.content.querySelector<HTMLElement>("#updates-view")!,chat=template.content.querySelector<HTMLElement>("#chat-preferences-view")!,devices=template.content.querySelector<HTMLElement>("#call-devices-view")!,cache=template.content.querySelector<HTMLElement>("#cache-view")!;
 let privateHost:HTMLElement|undefined;
 for(const [id,panel] of [["profile",profile],["appearance",appearance],["shortcuts",shortcuts],["voice",voice],["security",security],["updates",updates],["chat",chat],["devices",devices],["cache",cache]] as const){
  const slot=document.querySelector<HTMLElement>(`[data-account-panel-slot="${id}"]`);
  if(slot){if(id==="security"||id==="updates")panel.hidden=false;slot.replaceWith(panel);}else{if(!privateHost){privateHost=document.createElement("div");privateHost.hidden=true;document.body.append(privateHost);}privateHost.append(panel);}
 }
 const notice=document.createElement("template");notice.innerHTML=noticeMarkup;document.querySelector("[data-client-update-notice-slot]")!.replaceWith(notice.content);return{profile,appearance,shortcuts,voice,security,updates,chat,devices,cache};
}
export function paintAccountPanelDetails(email:string,admin:boolean){
 document.querySelector<HTMLElement>("#profile-email")!.textContent=email;
 document.querySelector<HTMLElement>("#profile-email-detail")!.textContent=email;
 document.querySelector<HTMLElement>("#profile-role")!.textContent=email?(admin?"Администратор сервера":"Пользователь"):"";
}