// Use the same TypeScript transform and Leaflet stylesheet as offline.cjs.
const ts = require('typescript')
module.exports = function (source) {
  const result = ts.transpileModule(source.replace(/import ['"]leaflet\/dist\/leaflet.css['"];?/, ''), {
    fileName: this.resourcePath, reportDiagnostics: true,
    compilerOptions: {module: ts.ModuleKind.ESNext, jsx: ts.JsxEmit.ReactJSX, target: ts.ScriptTarget.ES2022}
  })
  for (const diagnostic of result.diagnostics) {
    this.emitError(new Error(ts.flattenDiagnosticMessageText(diagnostic.messageText, '\n')))
  }
  return result.outputText
}
