import {useState} from 'react'
import {api,base,client,post,useData} from './api'

type Person={name:string,id:number|null,n:number}
type Face={id:number,asset:number,box:string,width:number|null,height:number|null,taken:string|null}
const tabs=['People','Unassigned','Hidden'] as const
const pageSize=60

function Portrait({id,face}:{id:number,face?:Face}){
 const [failed,fail]=useState(false)
 const [ratio,setRatio]=useState(1)
 const [x,y,w,h]=face?JSON.parse(face.box) as number[]:[0,0,1,1]
 const side=Math.max(w,h*ratio,.03)*1.5
 const crop=face?{width:100/side+'%',left:(.5-(x+w/2)/side)*100+'%',top:(.5-(y+h/2)*ratio/side)*100+'%'}:undefined
 return <span className={'portrait'+(face?' crop':'')}>
  {failed?'No thumbnail':<img src={base+'photos/'+id+'/cached-thumb'} loading="lazy" alt="" style={crop}
   onLoad={e=>setRatio(e.currentTarget.naturalHeight/e.currentTarget.naturalWidth)}
   onError={()=>fail(true)}/>}
 </span>
}

function Unassigned({people,view}:{people:Person[],view:(asset:number)=>void}){
 const [history,pages]=useState([0])
 const [chosen,select]=useState<number[]>([])
 const [name,setName]=useState('')
 const [busy,saving]=useState(false)
 const [message,setMessage]=useState('')
 const faces=useData<Face[]>('faces/unassigned?limit='+(pageSize+1)+'&after='+history[history.length-1])
 const rows=faces.data?.slice(0,pageSize)??[]
 const ids=chosen.filter(id=>rows.some(f=>f.id===id))
 function move(next:number[]){pages(next);select([]);setMessage('')}
 async function assign(){
  if(!ids.length||!name.trim()||busy)return
  saving(true)
  try{
   await api('faces/assign',{ids,name:name.trim()})
   setMessage('Assigned '+ids.length+' to '+name.trim())
   setName('')
   select([])
  }catch(e){setMessage(String(e))}
  finally{
   await client.invalidateQueries()
   saving(false)
  }
 }
 return <>
  <form className="people-action" onSubmit={e=>{e.preventDefault();void assign()}}>
   <input aria-label="Person name" placeholder="Choose or enter a name" list="known-people" value={name} onChange={e=>setName(e.target.value)} disabled={busy}/>
   <datalist id="known-people">{people.filter(p=>p.name).map(p=><option key={p.name} value={p.name}/>)}</datalist>
   <button className="primary" disabled={!ids.length||!name.trim()||busy}>Assign{ids.length?' ('+ids.length+')':''}</button>
   {!!ids.length&&<button type="button" disabled={busy} onClick={()=>select([])}>Clear</button>}
  </form>
  <p role="status">{message||faces.error?.message||(faces.isLoading?'Loading faces…':rows.length?'Select faces of the same person, then choose or enter their name.':'No unassigned faces on this page.')}</p>
  <div className="people-grid">{rows.map(f=><div key={f.id}>
   <button className="person" disabled={busy} aria-pressed={ids.includes(f.id)} aria-label={'Select face '+f.id} onClick={()=>select(ids.includes(f.id)?ids.filter(i=>i!==f.id):[...ids,f.id])}>
    <Portrait id={f.asset} face={f}/>
    {ids.includes(f.id)&&<b aria-hidden="true">✓</b>}
   </button>
   <button className="person-link" onClick={()=>view(f.asset)}>{f.taken?.slice(0,10)||'Open photo'} ↗</button>
  </div>)}</div>
  <div className="people-action">
   {history.length>1&&<button disabled={busy} onClick={()=>move(history.slice(0,-1))}>Previous</button>}
   {(faces.data?.length??0)>pageSize&&<button disabled={busy} onClick={()=>move([...history,rows[rows.length-1].id])}>Next</button>}
  </div>
 </>
}

export function People({people,open,view}:{people:Person[],open:(name:string)=>void,view:(id:number)=>void}){
 const [tab,setTab]=useState<typeof tabs[number]>('People')
 const hidden=tab==='Hidden'
 const other=useData<Person[]>('people?hidden=1',hidden)
 const list=hidden?other.data:people.filter(p=>p.name)
 return <section className="people-panel">
  <div className="segments" role="group" aria-label="People view">{tabs.map(t=><button key={t} aria-pressed={t===tab} onClick={()=>setTab(t)}>{t}</button>)}</div>
  {tab==='Unassigned'?<Unassigned people={people} view={view}/>:<>
   {hidden&&<p>Hidden people still appear in photos and photo details.</p>}
   {hidden&&other.error&&<p role="alert">{other.error.message}</p>}
   {list?.length===0&&<p>{hidden?'Nobody is hidden.':'No named people yet. Open Unassigned to name faces.'}</p>}
   <div className="people-grid">{list?.map(p=><div key={p.name}>
    <button className="person" disabled={!p.id} onClick={()=>open(p.name)}>
     {p.id&&<Portrait key={p.id} id={p.id}/>}
     <strong>{p.name}</strong> <small>{p.n}</small>
    </button>
    <button className="person-link" aria-label={(hidden?'Show ':'Hide ')+p.name} onClick={()=>void post('people/visibility',{name:p.name,hidden:!hidden})}>{hidden?'Show in People':'Hide'}</button>
   </div>)}</div>
  </>}
 </section>
}
