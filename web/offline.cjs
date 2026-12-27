// Alternate build for Linux workstations with cached JS packages but no native Vite binary.
const fs = require("node:fs")
const path = require("node:path")
const webpack = require("webpack")
const ts = require("typescript")
const build = "node_modules/.piktjure"
fs.mkdirSync(build, {recursive:true})
fs.mkdirSync("dist", {recursive:true})
for (const file of fs.readdirSync("src").filter(name => /\.tsx?$/.test(name))) {
  const src = fs.readFileSync("src/"+file,"utf8").replace(/import ['"]leaflet\/dist\/leaflet.css['"];?/, "")
  const js = ts.transpileModule(src, { compilerOptions: {
    module: ts.ModuleKind.ESNext, jsx: ts.JsxEmit.ReactJSX, target: ts.ScriptTarget.ES2022,
  }})
  fs.writeFileSync(build+"/"+file.replace(/tsx?$/, "js"), js.outputText)
}
fs.writeFileSync("dist/index.html", fs.readFileSync("index.html","utf8")
  .replace("src/main.tsx","main.js").replace("src/design.css","design.css"))
fs.writeFileSync("dist/design.css", fs.readFileSync("node_modules/leaflet/dist/leaflet.css","utf8")
  + fs.readFileSync("src/design.css","utf8"))
fs.cpSync("public","dist",{recursive:true})
webpack({
  module:{rules:[{test:/\.js$/,resolve:{fullySpecified:false}}]},
  mode:"production",entry:"./"+build+"/main.js",
  output:{filename:"main.js",path:path.resolve("dist")},
}, (err,res)=>{
  if(err || res.hasErrors()){
    console.error(err || res.toString({all:false,errors:true}))
    process.exitCode=1
  }
})
