import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { FrontendApp } from './frontend'
import { createMockHost } from './preview/mockHost'
const host = createMockHost('openwrt', 'standby')
createRoot(document.getElementById('root')!).render(<StrictMode><FrontendApp client={host} /></StrictMode>)
