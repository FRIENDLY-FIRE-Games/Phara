import {localAccountScope} from "./appearance-model.js";
// Additional device-local appearance choices. One entry is enough to get a
// row in settings, storage per account, export/import and the section reset.
// Each choice only sets data-<attribute> on <html>; the look lives in design.css.
type Option={slug:string;title:string;description:string;values:Record<string,string>;fallback:string};
export const appearanceOptions={
 backgroundTint:{slug:"background-tint",title:"Фон",description:"Оттенок фона и боковых панелей.",values:{neutral:"Нейтральный",accent:"С оттенком акцента"},fallback:"neutral"},
 contrast:{slug:"contrast",title:"Контраст",description:"Заметность границ и второстепенного текста.",values:{standard:"Обычный",high:"Повышенный"},fallback:"standard"},
 corners:{slug:"corners",title:"Скругление углов",description:"Панели, кнопки, поля и карточки.",values:{large:"Сильное",medium:"Обычное",small:"Небольшое",square:"Без скругления"},fallback:"medium"},
 panelGap:{slug:"panel-gap",title:"Отступы между панелями",description:"Расстояние между панелями и до края окна.",values:{wide:"Широкие",medium:"Обычные",narrow:"Узкие",line:"Тонкая линия"},fallback:"medium"},
 avatarShape:{slug:"avatar-shape",title:"Форма аватаров",description:"В чате, задачах и профиле.",values:{circle:"Круг",rounded:"Скруглённый квадрат"},fallback:"circle"},
 scrollbars:{slug:"scrollbars",title:"Полосы прокрутки",description:"Тонкие занимают меньше места, обычные проще захватить мышью.",values:{auto:"Обычные",thin:"Тонкие"},fallback:"auto"},
 interfaceSize:{slug:"interface-size",title:"Размер интерфейса",description:"Все надписи, кнопки и отступы сразу.",values:{small:"Мелкий",medium:"Обычный",large:"Крупный"},fallback:"medium"},
 statusStyle:{slug:"status-style",title:"Вид статусов",description:"Статусы задач в списке, на доске и в карточке.",values:{soft:"Мягкая плашка",solid:"Яркая плашка",dot:"Только точка"},fallback:"soft"},
 boardColumns:{slug:"board-columns",title:"Ширина колонок доски",description:"Одинаковая ширина всех колонок задач.",values:{narrow:"Узкая",medium:"Обычная",wide:"Широкая"},fallback:"medium"},
 documentWidth:{slug:"document-width",title:"Ширина документа",description:"Длина строки в документах.",values:{narrow:"Узкая",medium:"Обычная",full:"Вся панель"},fallback:"medium"},
 messageWidth:{slug:"message-width",title:"Ширина сообщений",description:"Длина строки в чате на широком экране.",values:{full:"Вся панель",readable:"Удобная для чтения"},fallback:"full"},
} as const satisfies Record<string,Option>;
export type AppearanceOption=keyof typeof appearanceOptions;
export const appearanceOptionNames=Object.keys(appearanceOptions) as AppearanceOption[];
export const isAppearanceOptionValue=(name:AppearanceOption,value:unknown):value is string=>typeof value==="string"&&Object.hasOwn(appearanceOptions[name].values,value);
export function appearanceOptionKey(name:AppearanceOption,origin:string,accountId?:number):string|undefined{const scope=localAccountScope(origin,accountId);return scope?`phara:appearance-${appearanceOptions[name].slug}:v1:${scope}`:undefined;}
export const appearanceOptionLabel=(name:AppearanceOption,value:string)=>(appearanceOptions[name].values as Record<string,string>)[value]??value;
