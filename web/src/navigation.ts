export const pages=['Timeline','Cameras','Videos','Folders','Public','Screenshots','Map','Equipment','Collections','People','Processing','Trash','Tasks','Settings']
const paths=pages.map(page=>page==='Timeline'?'photos':page.toLowerCase())

function photoKey(id:number){
 return id<0?'inbox-'+Math.abs(id):String(id)
}
function photoID(key:string|null){
 if(!key||!(/^(inbox-)?[0-9]+$/).test(key))return
 const id=Number(key.replace(/^inbox-/,'-'))
 if(Number.isSafeInteger(id)&&id!==0)return id
}

export function allPhotosLink(id:number,screenshot:boolean){
 const params=new URLSearchParams({focus:photoKey(id)})
 if(screenshot)params.set('screenshot','all')
 return galleryPath('Timeline',params)
}

export function personFilters(person:string|number){
 const params=new URLSearchParams({screenshot:'all'})
 if(typeof person==='number')params.set('face',String(person))
 else params.set('person',person)
 return params
}

export function galleryPath(page:string,filters:URLSearchParams,id?:number){
 const params=new URLSearchParams(filters)
 params.delete('page')
 let path='/'+(paths[pages.indexOf(page)]??'photos')
 if(page==='Public')params.delete('public')
 if(id){
  if(page!=='Timeline')params.set('source',path.slice(1))
  path='/photos/'+photoKey(id)
 }else if(page==='Folders'){
  const folder=params.get('folder')
  if(folder)path+='/'+folder.split('/').map(encodeURIComponent).join('/')
  params.delete('folder')
 }
 return path+(params.size?'?'+params:'')
}

export function readRoute(url:string){
 const [path,search]=url.split(/\?(.*)/s)
 const params=new URLSearchParams(search)
 const [,name,...parts]=path.replace(/\/$/,'').split('/')
 const photo=name==='photos'?photoID(parts[0]):undefined
 const legacy=params.get('page')||'Timeline'
 const source=photo?params.get('source')||'photos':name
 let page=pages[paths.indexOf(source)]??(pages.includes(legacy)?legacy:'Timeline')
 params.delete('page')
 params.delete('source')
 if(page==='Timeline'&&params.has('folder'))page='Folders'
 if(page==='Folders'){
  if(name==='folders'&&parts.length){
   try{params.set('folder',decodeURIComponent(parts.join('/')))}catch{params.set('folder',parts.join('/'))}
  }else if(!params.has('folder'))params.set('folder','')
 }
 if(page==='Public')params.set('public','true')
 // Consume the target once so normal scrolling and reload restoration take over.
 const focus=page==='Timeline'&&!photo?photoID(params.get('focus')):undefined
 params.delete('focus')
 return {page,params,photo,focus,path:galleryPath(page,params)}
}

export type Position={top:number,period?:string,item?:number,offset?:number}
const storageKey='piktjure.positions.v1'
function positions():[string,Position][]{
 try{
  const data=JSON.parse(localStorage.getItem(storageKey)||'[]')
  if(Array.isArray(data))return data.filter(e=>Array.isArray(e)&&Number.isFinite(e[1]?.top))
 }catch{}
 return []
}
export function recall(key:string){
 return positions().find(([k])=>k===key)?.[1]
}
let signingOut=false
export function clearPositions(){
 signingOut=true // Ignore the final pagehide flush on sign-out.
 try{localStorage.removeItem(storageKey)}catch{}
}
export function remember(key:string,position:Position){
 if(signingOut)return
 try{
  const other=positions().filter(([k])=>k!==key).slice(0,79)
  localStorage.setItem(storageKey,JSON.stringify([[key,position],...other]))
 }catch{} // Browsing still works with storage disabled.
}

export type GridGeometry={
 sections:{top:number,height:number,n:number,period:string|null,firstCol?:number}[]
 origin:number,cols:number,rowHeight:number,heading:number
}

export function capturePosition(top:number,grid?:GridGeometry):Position{
 if(!grid||top===0)return {top}
 const y=top-grid.origin
 const s=grid.sections.find(s=>s.top<=y&&s.top+s.height>y)
 if(!s)return {top}
 const into=y-s.top-grid.heading
 const row=Math.max(0,Math.floor(into/grid.rowHeight))
 return {top,period:s.period??'undated',item:Math.max(0,row*grid.cols-(s.firstCol??0)),offset:into-row*grid.rowHeight}
}

export function restorePosition(saved:Position,grid?:GridGeometry){
 if(!grid||saved.item===undefined||!Number.isFinite(saved.item)||!Number.isFinite(saved.offset))return saved.top
 const s=grid.sections.find(s=>(s.period??'undated')===saved.period)
 if(!s)return saved.top
 const row=Math.floor((Math.min(s.n-1,saved.item)+(s.firstCol??0))/grid.cols)
 return grid.origin+s.top+grid.heading+row*grid.rowHeight+Math.min(grid.rowHeight-1,saved.offset!)
}
