/** A whole-range move is non-noop and the current transactional timeline PUT
 * returns a Card with exactly one version increment and the effective due date.
 * Card has no timelineStart: existing authoritative timeline refresh supplies it.
 */
export function acceptsTimelineMoveReceipt(id:number,version:number,end:string|null,receipt:unknown):boolean {
  if(!Number.isSafeInteger(id)||id<1||!Number.isSafeInteger(version)||version<1||!Number.isSafeInteger(version+1)||typeof end!=="string"||!end||!receipt||typeof receipt!=="object"||Array.isArray(receipt))return false;
  const card=receipt as Record<string,unknown>;
  return card.id===id&&card.version===version+1&&card.dueDate===end;
}
