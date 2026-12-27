export type Mark='red'|'green'|'clear'
export function reviewShortcut(key:string,processing:boolean,alreadyRed:boolean){
 if(key.toLowerCase()==='x')return {action:'select',advance:false} as const
 if(key==='Delete')return alreadyRed?undefined:{action:'red',advance:false} as const
 if(!processing)return
 if(key==='+'||key==='=')return {action:'green',advance:true} as const
 if(key==='-')return {action:'red',advance:true} as const
 if(key==='0')return {action:'clear',advance:false} as const
}

export type SelectedFile={path:string;stamp:string;asset?:number;source?:'inbox'}
export function selectionKey(file:SelectedFile){
 return JSON.stringify([file.source,file.asset,file.path,file.stamp])
}
export function toggleSelection(old:Map<string,SelectedFile>,file:SelectedFile){
 const next=new Map(old)
 const key=selectionKey(file)
 if(!next.delete(key))next.set(key,file)
 return next
}
