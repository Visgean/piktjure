// A Home Screen launch may restore an old login document or omit the Strict
// cookie on its first navigation. Only check for an existing session here.
let checking = false
async function resume() {
  if (checking || document.hidden) return
  checking = true
  try {
    const response = await fetch('/api/v1/session', {cache:'no-store', credentials:'same-origin'})
    if (response.status === 204) location.replace(location.href)
  } catch {
    // Leave the form usable while the server is unreachable.
  } finally {
    checking = false
  }
}
window.addEventListener('pageshow', resume)
window.addEventListener('online', resume)
document.addEventListener('visibilitychange', resume)
resume()
