/** Info is the root, participants are one leaf. Header controls may enter
 * either state directly; only explicit back traverses the parent. */
export type ChannelPanel="info"|"members";
export type ChannelPanelAction={kind:"open";mode:ChannelPanel;toggle:boolean}|{kind:"back"}|{kind:"close"};
export function nextChannelPanel(current:ChannelPanel|undefined,action:ChannelPanelAction):ChannelPanel|undefined {
  if(action.kind==="close")return;
  if(action.kind==="back")return current==="members"?"info":undefined;
  return action.toggle&&current===action.mode?undefined:action.mode;
}
