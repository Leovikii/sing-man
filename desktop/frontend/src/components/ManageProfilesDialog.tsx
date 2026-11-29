import { useEffect, useRef } from 'react'
import { Button, Field, Input, MessageBar, MessageBarBody, Spinner, PresenceGroup } from '@fluentui/react-components'
import { Add16Regular, Delete16Regular } from '@fluentui/react-icons'
import { useApp } from '../state/AppContext'
import { ExpandMotion } from 'sing-ui/motion'
import { useLanguage } from 'sing-ui/language'

export function ManageProfiles({ onCancel }: { onCancel(): void }) {
  const app = useApp()
  const { locale, t } = useLanguage()
  const lastInputRef = useRef<HTMLInputElement>(null)
  const previousCount = useRef(0)
  const addButtonRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (app.showManageProfilesModal && app.manageProfilesList.length > previousCount.current) lastInputRef.current?.focus()
    previousCount.current = app.showManageProfilesModal ? app.manageProfilesList.length : 0
  }, [app.manageProfilesList.length, app.showManageProfilesModal])

  return (
    <section className="service-settings-page" aria-label={t("Manage profiles")}>
      <h2>{t("Manage profiles")}</h2>
      <ExpandMotion visible={!!app.manageProfilesError} unmountOnExit>
        <div className="expand-content"><MessageBar intent="error" layout="multiline" className="product-message-bar">
          <MessageBarBody>{app.manageProfilesError.split('\n').map(t).join('\n')}</MessageBarBody>
        </MessageBar></div>
      </ExpandMotion>
        <div className="profile-edit-list">
          {app.manageProfilesList.length === 0 ? <p className="empty-copy">{t("No profiles found")}</p> : null}
          <PresenceGroup>{app.manageProfilesList.map((profile, index) => (
            <ExpandMotion key={profile.id}
              onMotionStart={(_, data) => {
                const row = document.getElementById(`profile-draft-${profile.id}`)
                if (row) row.inert = data.direction === 'exit'
              }}>
            <div id={`profile-draft-${profile.id}`} className="profile-presence"><div className="profile-edit-row">
              <div className="profile-edit-fields">
                <Field label={t("Name")} required>
                  <Input
                    disabled={app.isSavingProfiles}
                    ref={index === app.manageProfilesList.length - 1 ? lastInputRef : undefined}
                    value={profile.name}
                    placeholder={t("Profile name")}
                    onChange={(_, data) => {
                      const next = [...app.manageProfilesList]
                      next[index] = { ...next[index], name: data.value }
                      app.setManageProfilesList(next)
                      app.setManageProfilesError('')
                    }}
                  />
                </Field>
                <Field label={t("Subscription URL")} required>
                  <Input
                    disabled={app.isSavingProfiles}
                    value={profile.url}
                    placeholder="https://..."
                    type="url"
                    onChange={(_, data) => {
                      const next = [...app.manageProfilesList]
                      next[index] = { ...next[index], url: data.value }
                      app.setManageProfilesList(next)
                    }}
                  />
                </Field>
              </div>
              <Button appearance="subtle" className="winbox-subtle-button winbox-icon-button danger-icon-button" icon={<Delete16Regular />} disabled={app.isSavingProfiles} aria-label={locale === 'zh-Hans' ? `删除${profile.name ? ` ${profile.name}` : '配置'}` : `Delete ${profile.name || 'profile'}`} onClick={(event) => {
                const row = event.currentTarget.closest('.profile-presence')
                const neighbor = row?.nextElementSibling || row?.previousElementSibling
                const target = neighbor?.querySelector('input') || addButtonRef.current
                target?.focus({ preventScroll: true })
                app.removeProfileFromManageList(profile.id)
              }} />
            </div></div>
            </ExpandMotion>
          ))}</PresenceGroup>
        </div>
      <div className="service-settings-actions">
        <Button ref={addButtonRef} disabled={app.isSavingProfiles} appearance="secondary" icon={<Add16Regular />} onClick={app.addNewDraftProfile}>{t("Add profile")}</Button>
        <Button appearance="primary" onClick={() => void app.saveManageProfiles()} disabled={!app.isManageProfilesChanged || app.isSavingProfiles} icon={app.isSavingProfiles ? <Spinner size="tiny" /> : undefined}>{t("Save")}</Button>
        <Button appearance="secondary" onClick={onCancel} disabled={app.isSavingProfiles}>{t("Cancel")}</Button>
      </div>
    </section>
  )
}
