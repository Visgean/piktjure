// The Go server serves these files on the same origin as the gallery API.
let previous
async function refresh(){
  try {
    if(document.hidden)return
    const response=await fetch('/revision.json',{cache:'no-store'})
    if(!response.ok)return
    const next=await response.json()
    if(previous && next.html!==previous.html)return location.reload()
    if(previous && next.css!==previous.css){
      const link=document.querySelector('link[href^="/design.css"]')
      const replacement=link.cloneNode()
      replacement.href='/design.css?v='+next.css
      replacement.onload=()=>link.remove()
      link.after(replacement)
    }
    previous=next
    if(next.js!==__webpack_hash__ && module.hot.status()==='idle'){
      const changed=await module.hot.check(true)
      if(!changed)return location.reload()
    }
  } catch(error) {
    if(['abort','fail'].includes(module.hot.status()))return location.reload()
    console.warn('Waiting for Piktjure web build',error)
  } finally {
    setTimeout(refresh,600)
  }
}
refresh()
