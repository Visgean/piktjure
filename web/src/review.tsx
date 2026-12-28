import {useEffect,useState} from 'react'
import {api,base,client,FullPhoto,useData} from './api'

import {Movie,movieName} from './video'
import {usePhotoZoom,useSwipe} from './zoom'
import {useSelection,selectFocused} from './selection'
import {reviewShortcut,type Mark} from './reviewKeys'
type Item={path:string;stamp:string;state:string;id?:string;due?:number;error?:string;target?:string;base?:string}
type Listing={items:Item[];root:string;inbox:string}
const identity=(item:Item)=>item.path+'|'+item.stamp
export function imageURL(item:Pick<Item,'path'|'stamp'>&{id?:string|number},trash:boolean,large=false){
 const params=new URLSearchParams(trash?{id:String(item.id)}:{path:item.path,stamp:item.stamp})
 if(large)params.set('large','1')
 return base+'review/image?'+params
}
function useKeys(mark:(m:Mark,advance:boolean)=>void,enabled:boolean,processing:boolean,alreadyRed:boolean,select:()=>void){
 useEffect(()=>{
  if(!enabled)return
  function key(e:KeyboardEvent){
   if((e.shiftKey&&e.key==='Delete')||e.isComposing||e.ctrlKey||e.altKey||e.metaKey||e.repeat||e.defaultPrevented||(e.target instanceof HTMLElement&&e.target.closest('input,textarea,select,[contenteditable]')))return
   const shortcut=reviewShortcut(e.key,processing,alreadyRed)
   if(shortcut){
    e.preventDefault()
    if(shortcut.action==='select')select()
    else mark(shortcut.action,shortcut.advance)
   }
  }
  window.addEventListener('keydown',key)
  return ()=>window.removeEventListener('keydown',key)
 })
}
function Labels({state,mark,busy}:{state?:string;mark:(m:Mark)=>void;busy:boolean}){
 return <div className="review-labels">
  <button className="keep" disabled={busy} aria-pressed={state==='green'} title="Keep (+)" onClick={()=>mark('green')}>+ Keep</button>
  <button className="reject" disabled={busy} aria-pressed={state==='red'} title="Move to Trash in 24 hours, then delete after 30 days (−)" onClick={()=>mark('red')}>− Reject</button>
  {state&&<button disabled={busy} onClick={()=>mark('clear')} title="Clear label (0)">Undo</button>}
 </div>
}
export function DeletionMark({asset,file}:{asset:number;file?:{path:string;stamp:string;label?:string}}){
 const selection=useSelection()
 const item=file&&{asset,path:file.path,stamp:file.stamp}
 const [ambiguous,setAmbiguous]=useState(false)
 const [busy,setBusy]=useState(false)
 async function mark(action:Mark){
  if(!file){setAmbiguous(true);return}
  if(busy)return
  setBusy(true)
  try{
   await api('review',{asset,path:file.path,stamp:file.stamp,action})
   await client.invalidateQueries({queryKey:['photos/'+asset]})
   void client.invalidateQueries({predicate:q=>String(q.queryKey[0]).startsWith('photos?')&&String(q.queryKey[0]).includes('grid=1')})
   void client.invalidateQueries({queryKey:['review?view=trash']})
  }catch(e){alert(String(e))}finally{setBusy(false)}
 }
 useKeys(mark,!busy&&!selection.busy,false,file?.label==='red',()=>item?selection.toggle(item):setAmbiguous(true))
 if(!file&&ambiguous)return <small role="status">Multiple copies · open a specific folder in Info to mark one.</small>
 return <>{item&&selection.has(item)&&<small className="selected-note">✓ Selected</small>}
 {file?.label==='red'&&<div className="pending-deletion" role="status">Marked for Trash <button disabled={busy} onClick={()=>mark('clear')}>Undo</button></div>}</>
}
export function InboxControls({item,close}:{item:Pick<Item,'path'|'stamp'>;close:()=>void}){
 const selection=useSelection()
 const [busy,setBusy]=useState(false)
 const file={source:'inbox' as const,path:item.path,stamp:item.stamp}
 async function mark(action:Mark){
  if(busy)return
  setBusy(true)
  try{
   await api('review',{...file,action})
   if(action==='red')close()
   await client.invalidateQueries()
  }catch(e){alert(String(e))}finally{setBusy(false)}
 }
 useKeys(mark,!busy&&!selection.busy,false,false,()=>selection.toggle(file))
 return <small className="selected-note">{selection.has(file)?'✓ Selected · ':''}Processing</small>
}
function caption(i:Item){
 if(i.state==='green')return 'Keep'
 if(!i.due)return 'Unreviewed'
 const day=new Date(i.due*1000).toLocaleString()
 return (i.state==='red'?'Moves to Trash ':i.state==='filed'?'Undo available until ':'Deletes ')+day
}
export function Review({trash,start}:{trash:boolean;start?:string}){
 const selection=useSelection()
 const entry=(i:Item)=>({source:'inbox' as const,path:i.path,stamp:i.stamp})
 const query='review?view='+(trash?'trash':'inbox')
 const {data,error,refetch}=useData<Listing>(query)
 const [month,setMonth]=useState('2026-12')
 const [focus,setFocus]=useState(start??'')
 const [loaded,setLoaded]=useState('')
 const [broken,setBroken]=useState('')
 const [busy,setBusy]=useState(false)
 const [notice,setNotice]=useState('')
 const [tab,setTab]=useState('all')
 const items=data?.items??[]
 const green=items.filter(i=>i.state==='green')
 const visible=items.filter(i=>tab==='all'||(i.state||'new')===tab)
 const key=(i:Item)=>trash?i.id!:identity(i)
 const idx=visible.findIndex(i=>key(i)===focus)
 const current=visible[idx]
 const photoZoom=usePhotoZoom(current?focus:'')
 const destination=data?.root+'/'+month.replace('-','/phone/')
 useSwipe(photoZoom.ref,step,!!current)
 function step(n:number){if(visible[idx+n])setFocus(key(visible[idx+n]))}
 useEffect(()=>{
  if(!current)return
  function onKey(e:KeyboardEvent){
   if(e.key==='Escape')setFocus('')
   if(e.target instanceof HTMLVideoElement)return
   if(e.key==='ArrowRight')step(1)
   if(e.key==='ArrowLeft')step(-1)
  }
  window.addEventListener('keydown',onKey)
  return ()=>window.removeEventListener('keydown',onKey)
 })
 async function mark(action:Mark,advance=action!=='clear'){
  if(!current||busy||trash||loaded!==focus)return
  setBusy(true)
  try{
   const result=await api<Item>('review',{source:'inbox',action,path:current.path,stamp:current.stamp})
   const updated=action==='clear'?{...current,state:'',due:undefined}:{...current,...result}
   void client.invalidateQueries({predicate:q=>String(q.queryKey[0]).includes('inbox=1')||q.queryKey[0]==='neighbors'||String(q.queryKey[0]).startsWith('photos/-')})
   client.setQueryData<Listing>([query],old=>old&&({...old,items:old.items.map(i=>key(i)===focus?updated:i)}))
   void client.invalidateQueries({queryKey:['review?view=trash']})
   if(advance&&visible[idx+1]){setLoaded('');step(1)}
  }catch(e){alert(String(e))}finally{setBusy(false)}
 }
 useKeys(mark,!!current&&!trash&&!busy&&!selection.busy,true,current?.state==='red',()=>selection.toggle(entry(current)))
 async function move(batch:Item[],action:'undo'|'file'){
  if(busy)return
  if(action==='file'&&!confirm('Move '+batch.length+' green photos to '+destination+'?'))return
  setBusy(true);setNotice('')
  const failures:string[]=[]
  try{
   for(const i of batch){
    try{await api('review',{action,id:i.id,month})}catch(e){failures.push(i.path+' · '+String(e))}
   }
   if(action==='file')await api('index/rescan',{})
   setNotice(failures.length?failures.join('\n'):action==='file'?'Filed '+batch.length+' photos. Undo in Trash → Filed.':'Undone')
   setFocus('')
   await client.invalidateQueries()
  }catch(e){setNotice(String(e))}finally{setBusy(false)}
 }
 if(error)return <p role="alert">{String(error)} <button onClick={()=>refetch()}>Retry</button></p>
 if(!data)return <p>Loading photos…</p>
 const tabs=trash?[['all','All'],['red','Pending'],['trash','Trash'],['filed','Filed']]:[['all','All'],['new','Unreviewed'],['green','Green'],['red','Red']]
 return <section className="review">
 {trash?<p>Rejected photos wait 24 hours before moving to Trash. Trash is permanently deleted after 30 days. Filed photos stay in your library.</p>:
 <><h3>Processing location</h3><p>{data.inbox}</p>
 <div className="tools"><input type="month" aria-label="Destination month" value={month} onChange={e=>setMonth(e.target.value)}/>
 <span>{destination}</span><button className="primary" disabled={!month||busy||!green.length} onClick={()=>move(green,'file')}>File green ({green.length})</button></div>
 <p>Open a photo and press + to keep or − to reject and advance. X selects photos. Delete marks for Trash. Press 0 to clear a label. Red photos move to Trash after 24 hours and are deleted 30 days later.</p></>}
 <div className="tools">{tabs.map(([id,name])=><button key={id} className={tab===id?'active':''} onClick={()=>{setFocus('');setTab(id)}}>{name} · {id==='all'?items.length:items.filter(i=>(i.state||'new')===id).length}</button>)}
 <button onClick={()=>refetch()}>Refresh</button></div>
 {notice&&<p role="status" style={{whiteSpace:'pre-line'}}>{notice}</p>}
 {!visible.length&&<p>No photos here.</p>}
 <div className="cards">{visible.map(i=><article key={key(i)} data-mark={i.state}>
 <button className="review-card" aria-pressed={trash?undefined:selection.has(entry(i))}
 onKeyDown={e=>{if(!trash)selectFocused(e,entry(i),selection)}}
 onClick={e=>{if(!trash&&(e.ctrlKey||e.metaKey)){selection.toggle(entry(i));return}setLoaded('');setFocus(key(i))}}>
 <img loading="lazy" decoding="async" src={imageURL(i,trash)} alt={i.path}/>
 <strong>{movieName(i.path)?'▶ ':''}{i.path}</strong><small>{caption(i)}</small></button>
 {i.error&&<p role="alert">{i.error}</p>}
 {trash&&<><small>{i.state==='filed'?i.target:i.base}</small><button disabled={busy} onClick={()=>move([i],'undo')}>{i.state==='trash'?'Restore':'Undo'}</button></>}
 </article>)}</div>
 {current&&<div className="viewer review-view" role="dialog" aria-label="Review photograph">
 <div className="stage" data-mark={current.state}>
 <div className="viewbar"><button onClick={()=>setFocus('')}>✕</button><span>{!trash&&selection.has(entry(current))?'✓ Selected · ':''}{current.path} · {idx+1} / {visible.length}</span>
 {trash?<button disabled={busy} onClick={()=>move([current],'undo')}>Undo</button>:<Labels state={current.state} busy={busy||loaded!==focus} mark={mark}/>}</div>
 <div className={photoZoom.scale>1?'print zoom':'print'} ref={photoZoom.ref}>
 {movieName(current.path)?<Movie key={focus} url={imageURL(current,trash)+'&play=1'} poster={imageURL(current,trash)} onReady={()=>setLoaded(focus)}/>:<div className="photo-surface" key={focus} style={photoZoom.size}>
 <img className="review-full" src={imageURL(current,trash,true)} alt={current.path} onLoad={()=>{setLoaded(focus);setBroken('')}} onError={()=>setBroken(focus)}/>
 {photoZoom.full&&<FullPhoto src={imageURL(current,trash)+'&inline=1'}/>}
 </div>}</div>
 {visible[idx+1]&&loaded===focus&&<img hidden src={imageURL(visible[idx+1],trash,true)} fetchPriority="low" alt=""/>}
 {idx>0&&<button className="prev" onClick={()=>step(-1)}>‹</button>}
 {visible[idx+1]&&<button className="next" onClick={()=>step(1)}>›</button>}
 <small>{broken===focus?'Preview unavailable':loaded!==focus?'Loading…':caption(current)}</small>
 </div></div>}
 </section>
}
