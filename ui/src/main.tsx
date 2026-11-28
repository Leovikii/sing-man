import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { FrontendApp } from './frontend'
import { createMockHost } from './preview/mockHost'
import { PreviewApp } from './preview/PreviewApp'

const product = new URLSearchParams(location.search).get('product')
const app = product === 'web' || product === 'desktop'
  ? <FrontendApp client={createMockHost(product, 'standby')} />
  : <PreviewApp />

createRoot(document.getElementById('root')!).render(<StrictMode>{app}</StrictMode>)
