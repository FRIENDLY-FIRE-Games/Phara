export const consoleSections=["overview","users","invite","teams","sessions","domains","service-accounts","diagnostics","audit"] as const;
export type ConsoleSection=typeof consoleSections[number];
export type ConsoleMetric="spaces"|"teams"|"domains"|"rememberDays";
export type ConsoleSearchEntry={section:ConsoleSection;title:string;description:string;target?:string};
const entries:readonly ConsoleSearchEntry[]=[
 {section:"overview",title:"Обзор",description:"Текущая сводка, пространства, команды, доступность сервисов"},
 {section:"users",title:"Пользователи",description:"Каталог учётных записей сервера, статус активации и роль"},
 {section:"users",title:"Поиск пользователя",description:"Имя, тег, почта или ID",target:"#admin-users input[name=q]"},
 {section:"invite",title:"Приглашения",description:"Приглашение нового пользователя",target:"#invite input[name=email]"},
 {section:"teams",title:"Команды",description:"Создание команды и управление участниками"},
 {section:"teams",title:"Название команды",description:"Создать команду",target:"#create-team input[name=name]"},
 {section:"teams",title:"Команда",description:"Выбрать команду для просмотра участников",target:"#team-select"},
 {section:"teams",title:"Почта сотрудника",description:"Добавить участника в выбранную команду",target:"#add-team-member input[name=email]"},
 {section:"sessions",title:"Вход и сеансы",description:"Настройки срока сохранения входа"},
 {section:"sessions",title:"Срок «Запомнить меня» (дни)",description:"Длительность входа с отмеченной галочкой; обычный вход действует 12 часов",target:"#session-settings input[name=rememberDays]"},
 {section:"domains",title:"Домены регистрации",description:"Разрешённые домены электронной почты, по одному на строку",target:"#registration-domains textarea[name=domains]"},
 {section:"service-accounts",title:"Служебные записи",description:"Управление служебными записями и токенами"},
 {section:"service-accounts",title:"Название служебной записи",description:"Создать служебную запись для интеграции",target:"#create-service-account input[name=name]"},
 {section:"diagnostics",title:"Диагностика сервера",description:"Время работы API, память Go, готовность, соединения PostgreSQL и доступность сервисов",target:"#diagnostics-refresh"},
 {section:"audit",title:"Журнал аудита",description:"Просмотр времени, действий и результатов событий сервера"},
];
export function consoleSection(value:unknown):ConsoleSection{return consoleSections.includes(value as ConsoleSection)?value as ConsoleSection:"overview";}
export function consolePreferenceKey(accountId:unknown):string|undefined{return typeof accountId==="number"&&Number.isSafeInteger(accountId)&&accountId>0?"phara:system-console:v1:"+accountId:undefined;}
const normalize=(value:string)=>value.toLocaleLowerCase("ru").replace(/ё/g,"е");
export function searchConsole(query:string):ConsoleSearchEntry[]{
 const terms=normalize(query.slice(0,160).trim()).split(/\s+/).filter(Boolean);
 if(!terms.length)return [];
 return entries.filter(entry=>terms.every(term=>normalize(entry.title+" "+entry.description).includes(term)));
}
export function consoleMetric(key:ConsoleMetric,value:unknown):number|undefined{
 return typeof value==="number"&&Number.isSafeInteger(value)&&value>=0&&(key!=="rememberDays"||(value>=1&&value<=365))?value:undefined;
}
export type ServiceState="available"|"unavailable"|"disabled";
export function consoleServices(value:unknown):Partial<Record<"workspace"|"messenger",ServiceState>>{
 const list=(value as {services?:unknown}|null)?.services;if(!Array.isArray(list))return {};
 const result:Partial<Record<"workspace"|"messenger",ServiceState>>={};
 for(const id of ["workspace","messenger"] as const){
  const found=list.filter(item=>item&&typeof item==="object"&&item.id===id);if(found.length!==1)continue;
  const item=found[0],required=id==="workspace"?["workspace-v1"]:["platform-session-v1","webhook-v1"];
  if(item.route!==(id==="workspace"?"/":"/messenger/")||!Array.isArray(item.capabilities)||!required.every(cap=>item.capabilities.includes(cap)))continue;
  if(item.enabled===true&&(item.availability==="available"||item.availability==="unavailable"))result[id]=item.availability;
  else if(id==="messenger"&&item.enabled===false&&item.availability==="disabled")result[id]="disabled";
 }
 return result;
}

export const aggregateKeys=["accounts","activeAccounts","tasks","documents","attachmentBytes"] as const;
export type AggregateKey=typeof aggregateKeys[number];
type AggregateMetric={state:"exact";value:number}|{state:"limit"|"unavailable"};
type AggregateHistory={state:"exact";days7:number;days30:number;days90:number}|{state:"limit"|"unavailable"};
export type ConsoleAggregate={asOf:string;rowLimit:number;historyLimit:number;metrics:Record<AggregateKey,AggregateMetric>;retainedTaskCreations:AggregateHistory};
const record=(value:unknown):value is Record<string,unknown>=>!!value&&typeof value==="object"&&!Array.isArray(value);
const nonNegative=(value:unknown):value is number=>typeof value==="number"&&Number.isSafeInteger(value)&&value>=0;
export function parseConsoleAggregate(raw:unknown):ConsoleAggregate|undefined {
 if(!record(raw)||typeof raw.asOf!=="string"||raw.asOf.length>64||!Number.isFinite(Date.parse(raw.asOf))||!nonNegative(raw.rowLimit)||raw.rowLimit<1||raw.rowLimit>100_000||!nonNegative(raw.historyLimit)||raw.historyLimit<1||raw.historyLimit>raw.rowLimit||!record(raw.metrics)||!record(raw.retainedTaskCreations))return;
 const metrics={} as Record<AggregateKey,AggregateMetric>;
 for(const key of aggregateKeys){const m=raw.metrics[key];if(!record(m))return;
  if(m.state==="exact"&&nonNegative(m.value)&&(key==="attachmentBytes"||m.value<=raw.rowLimit))metrics[key]={state:"exact",value:m.value};
  else if((m.state==="limit"||m.state==="unavailable")&&!Object.hasOwn(m,"value"))metrics[key]={state:m.state};else return;
 }
 if(metrics.accounts.state!==metrics.activeAccounts.state||metrics.accounts.state==="exact"&&metrics.activeAccounts.state==="exact"&&metrics.activeAccounts.value>metrics.accounts.value)return;
 const h=raw.retainedTaskCreations;let history:AggregateHistory;
 if(h.state==="exact"&&nonNegative(h.days7)&&nonNegative(h.days30)&&nonNegative(h.days90)&&h.days7<=h.days30&&h.days30<=h.days90&&metrics.tasks.state==="exact"&&h.days90<=metrics.tasks.value&&metrics.tasks.value<=raw.historyLimit)history={state:"exact",days7:h.days7,days30:h.days30,days90:h.days90};
 else if((h.state==="limit"||h.state==="unavailable")&&!["days7","days30","days90"].some(key=>Object.hasOwn(h,key)))history={state:h.state};else return;
 return {asOf:raw.asOf,rowLimit:raw.rowLimit,historyLimit:raw.historyLimit,metrics,retainedTaskCreations:history};
}
