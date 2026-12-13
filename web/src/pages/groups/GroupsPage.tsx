import { useState } from 'react'
import { LOCAL, useGroups, type Group } from '../../api/groups'
import { idpKindLabels, useIdPs } from '../../api/idps'
import { useUsers } from '../../api/users'
import { Button } from '../../components/Button'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { LocalGroupForm } from './LocalGroupForm'

/** Groups of the identity providers, and local ones. Only those change here. */
export function GroupsPage() {
  const groups = useGroups()
  const users = useUsers()
  const idps = useIdPs()
  const [open, setOpen] = useState<Group | 'new'>()
  const emails = new Map(users.data?.map((u) => [u.id, u.email]))
  const members = (g: Group) =>
    g.members.map((m) => emails.get(m) ?? m).join(', ') || <Muted>Nobody</Muted>
  // Password accounts have no groups of their own, only local ones.
  const external =
    idps.data?.flatMap((p) =>
      p.kind === 'password' ? [] : [{ ...p, kind: p.kind }],
    ) ?? []
  const providers = external.map((p) => p.name).join(', ')
  const withoutGroups = external.filter(
    (p) => (p.kind === 'entra' || p.kind === 'google') && !p.syncs,
  )
  return (
    <Page
      title="Groups"
      actions={<Button onClick={() => setOpen('new')}>Add local group</Button>}
    >
      <InfoBox>
        Policies use groups to say who can ask and who approves. There are two
        kinds: groups that come from your identity provider, and local groups
        that you make here.
      </InfoBox>
      <Loaded query={groups}>
        {(list) => {
          const local = list.filter((g) => g.idp_id === LOCAL)
          const provided = list.filter((g) => g.idp_id !== LOCAL)
          return (
            <>
              {external.length > 0 && (
                <>
                  <h2>From your identity provider</h2>
                  <InfoBox>
                    <p>
                      These groups live in <strong>{providers}</strong>. Add and
                      remove members there, not here. Groups of Microsoft Entra
                      ID and Google Workspace are read every 15 minutes. With
                      another provider, leasegate reads the groups of a person
                      each time they log in, so a group appears after its first
                      member has logged in.
                    </p>
                    {withoutGroups.map((p) => (
                      <p key={p.id}>
                        Groups of <strong>{p.name}</strong> (
                        {idpKindLabels[p.kind]}) are not read: add a service
                        account key on the Identity providers page, or use local
                        groups.
                      </p>
                    ))}
                  </InfoBox>
                  {provided.length === 0 ? (
                    <Muted>No groups yet.</Muted>
                  ) : (
                    <Table columns={['Group', 'Identity provider', 'Members']}>
                      {provided.map((g) => (
                        <tr key={g.id}>
                          <td>
                            <strong>{g.name}</strong>
                            <Muted>{g.id}</Muted>
                          </td>
                          <td>
                            {idps.data?.find((p) => p.id === g.idp_id)?.name ??
                              g.idp_id}
                          </td>
                          <td>{members(g)}</td>
                        </tr>
                      ))}
                    </Table>
                  )}
                </>
              )}
              <h2>Local groups</h2>
              <InfoBox>
                You make these here, and they exist only in leasegate.
                {external.length > 0 && (
                  <>
                    {' '}
                    You will not find them in <strong>{providers}</strong>. Use
                    one when your identity provider has no group that fits.
                  </>
                )}{' '}
                Its members can be anyone who logs in here.
              </InfoBox>
              {local.length === 0 ? (
                <Muted>No local groups yet.</Muted>
              ) : (
                <Table columns={['Group', 'Members', '']}>
                  {local.map((g) => (
                    <tr key={g.id}>
                      <td>
                        <strong>{g.name}</strong>
                        <Muted>{g.id}</Muted>
                      </td>
                      <td>{members(g)}</td>
                      <td>
                        <Button
                          variant="secondary"
                          aria-label={`Edit ${g.name}`}
                          onClick={() => setOpen(g)}
                        >
                          Edit
                        </Button>
                      </td>
                    </tr>
                  ))}
                </Table>
              )}
            </>
          )
        }}
      </Loaded>
      {open && (
        <LocalGroupForm
          group={open === 'new' ? undefined : open}
          onClose={() => setOpen(undefined)}
        />
      )}
    </Page>
  )
}
