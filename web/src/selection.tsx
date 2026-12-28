import {createContext,useContext,useEffect,useMemo,useState,type ReactNode,type KeyboardEvent} from 'react'
import {api,client} from './api'
import {type Mark,selectionKey,toggleSelection,type SelectedFile} from './reviewKeys'

type Selection={
 has:(file:SelectedFile)=>boolean
 toggle:(file:SelectedFile)=>void
 busy:boolean
}
const Context=createContext<Selection|null>(null)
export function useSelection(){return useContext(Context)!}

export function selectFocused(e:KeyboardEvent,file:SelectedFile,selection:Selection){
 if(e.repeat||e.ctrlKey||e.altKey||e.metaKey||e.nativeEvent.isComposing||document.querySelector('.viewer'))return
 if(e.key.toLowerCase()==='x'){
  e.preventDefault()
  selection.toggle(file)
 }
}

export function SelectionProvider({scope,children}:{scope:string;children:ReactNode}){
 const [entries,setEntries]=useState(new Map<string,SelectedFile>())
 const [busy,setBusy]=useState(false)
 const [previous,setPrevious]=useState(scope)
 if(previous!==scope){
  setPrevious(scope)
  setEntries(new Map())
 }
 const selection=useMemo<Selection>(()=>({
  has:file=>entries.has(selectionKey(file)),
  toggle:file=>{if(!busy)setEntries(old=>toggleSelection(old,file))},
  busy
 }),[entries,busy])
 const inbox=Array.from(entries.values()).every(file=>file.source==='inbox')
 async function apply(action:Mark){
  if(!entries.size||busy)return
  if(action==='red'&&!confirm('Mark '+entries.size+' selected photos for Trash? They will move in 24 hours and be deleted 30 days later.'))return
  setBusy(true)
  const failed:string[]=[]
  const completed=new Set<string>()
  try{
   for(const [key,file] of entries){
    try{
     await api('review',{...file,action})
     completed.add(key)
    }catch(e){failed.push(file.path+' · '+String(e))}
   }
   setEntries(current=>{
    const remaining=new Map(current)
    for(const key of completed)remaining.delete(key)
    return remaining
   })
   await client.invalidateQueries()
   if(failed.length)alert('Could not update '+failed.length+' files.\n'+failed.slice(0,5).join('\n'))
  }finally{setBusy(false)}
 }
 useEffect(()=>{
  if(!entries.size)return
  function key(e:globalThis.KeyboardEvent){
   if(e.key!=='Delete'||e.repeat||e.isComposing||e.defaultPrevented||e.metaKey||e.ctrlKey||e.altKey||e.shiftKey||
     (e.target instanceof HTMLElement&&e.target.closest('input,textarea,select,[contenteditable]')))return
   e.preventDefault()
   void apply('red')
  }
  window.addEventListener('keydown',key,true)
  return ()=>window.removeEventListener('keydown',key,true)
 })
 return <Context.Provider value={selection}>{children}
 {entries.size>0&&<div className="selection-bar" role="toolbar" aria-label="Selected photos">
  <strong aria-live="polite">{entries.size} selected</strong>
  {inbox&&<button disabled={busy} onClick={()=>apply('green')}>Keep</button>}
  <button disabled={busy} onClick={()=>apply('red')}>Mark for Trash</button>
  <button disabled={busy} onClick={()=>apply('clear')}>Clear labels</button>
  <button disabled={busy} onClick={()=>setEntries(new Map())}>Deselect</button>
 </div>}
 </Context.Provider>
}
