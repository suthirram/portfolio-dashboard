// Browser fixture for glassScale.browser.test.ts (PD-066): the real glass
// stylesheet and real components inside the glass shell. ?view= picks one:
//   bare      a GlassPageHeader with no actions (title-only page)
//   toolbar   a GlassPageHeader with an action (Gold)
// The theme is not set here: the header's own useTheme reads the choice the
// test stores in localStorage and applies it to <html>, as in the app.
import ReactDOM from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import '../../index.css'
import { GlassPageHeader } from '../../components/shell/GlassPageHeader'

document.documentElement.dataset.ui = 'v2'

const views = {
  bare: <GlassPageHeader title="Watchlist" description="Symbols you follow, with live prices, ranges and P/E." />,
  toolbar: <GlassPageHeader title="Gold" actions={<button type="button" className="btn-primary">Add purchase</button>} />,
}
const chosen = new URLSearchParams(window.location.search).get('view') as keyof typeof views

ReactDOM.createRoot(document.getElementById('root')!).render(
  <MemoryRouter>
    <div className="shell">
      <div className="shell-content">{views[chosen]}</div>
    </div>
  </MemoryRouter>,
)
