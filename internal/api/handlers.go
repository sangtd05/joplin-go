package api

import (
	"database/sql"
	"fmt"
	"joplin-go/internal/apperr"
	"joplin-go/internal/model"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxBufferedBody = 10 * 1024 * 1024

func (a *API) handlePing(c *Ctx) error {
	return c.json(map[string]any{"status": "ok", "message": fmt.Sprintf("%s is running", a.S.Cfg.AppName)})
}

func (a *API) handleCreateSession(c *Ctx) error {
	if err := c.parseBody(); err != nil {
		return err
	}
	email := c.fieldStr("email")
	password := c.fieldStr("password")
	if !a.S.Cfg.EmailLoginEnabled && !model.IsApplicationID(email) {
		return apperr.Forbidden("Email and password sign-in is not supported on this server. Please sign in again using the browser.")
	}
	if err := a.limiters.loginIP.consume("ip:"+c.ip, "Too many login attempts", limitUnitSeconds); err != nil {
		return err
	}
	isApp := model.IsApplicationID(email)
	var sess *model.Session
	if isApp {
		s, err := a.S.Authenticate(a.S.DB, email, password)
		if err != nil {
			return err
		}
		sess = s
	} else {
		err := a.limiters.loginAccount.run(email, password, func() error {
			s, err := a.S.Authenticate(a.S.DB, email, password)
			if err != nil {
				return err
			}
			sess = s
			return nil
		})
		if err != nil {
			return err
		}
	}
	platform, _ := c.fieldInt("platform")
	appType, _ := c.fieldInt("type")
	version := c.fieldStr("version")
	if err := a.S.UpdateApplicationOnNewLogin(a.S.DB, email, c.ip, platform, appType, version); err != nil {
		return err
	}
	return c.json(map[string]any{"id": sess.ID, "user_id": sess.UserID})
}

func (a *API) handleLoginWithCode(c *Ctx) error {
	if err := a.limiters.loginCodeIP.consume("ip:"+c.ip, "Too many login attempts", limitUnitSeconds); err != nil {
		return err
	}
	code := c.sub.ID
	if code == "" {
		return apperr.BadRequest("Bad Request")
	}
	if err := a.limiters.loginCodeFailures.check("all", "Too many invalid login codes", limitUnitMinutes); err != nil {
		return err
	}
	sess, err := a.S.AuthCodeLogin(a.S.DB, code)
	if err != nil {
		return err
	}
	if sess == nil {
		if cerr := a.limiters.loginCodeFailures.consume("all", "Too many invalid login codes", limitUnitMinutes); cerr != nil {
			return cerr
		}
		return apperr.BadRequest("Bad Request")
	}
	return c.json(map[string]any{"id": sess.ID, "user_id": sess.UserID})
}

func (a *API) handleApplicationAuth(c *Ctx) error {
	var out map[string]any
	err := a.S.WithTx(func(tx *sql.Tx) error {
		var err error
		out, err = a.S.CreateAppPassword(tx, c.sub.ID, c.ip)
		return err
	})
	if err != nil {
		return err
	}
	return c.json(out)
}

func (a *API) handleGetItem(c *Ctx) error {
	item, err := a.S.LoadItemByName(a.S.DB, c.owner.ID, pathToName(c.sub.ID))
	if err != nil {
		return err
	}
	if item == nil {
		return apperr.NotFound(fmt.Sprintf("Not found: %s", c.sub.ID))
	}
	return c.json(itemApiOutput(item))
}

func (a *API) handleDeleteItem(c *Ctx) error {
	name := pathToName(c.sub.ID)
	if c.sub.ID == "root" || c.sub.ID == "root:/:" {
		if a.S.Cfg.Env != "dev" {
			return apperr.New(400, "Deleting the root is not allowed")
		}
		err := a.S.WithTx(func(tx *sql.Tx) error {
			return a.S.DeleteAllForUser(tx, c.owner.ID)
		})
		if err != nil {
			return err
		}
		return c.empty()
	}
	err := a.S.WithTx(func(tx *sql.Tx) error {
		items, err := a.S.LoadItemsByNames(tx, []string{c.owner.ID}, []string{name}, false)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return apperr.NotFound(fmt.Sprintf("Not found: %s", c.sub.ID))
		}
		for _, it := range items {
			if err := a.S.CheckItemAllowed(tx, c.owner, "delete", it); err != nil {
				return err
			}
		}
		return a.S.DeleteForUser(tx, c.owner.ID, items, true)
	})
	if err != nil {
		if apperr.HTTPCode(err) == 404 {
			return c.empty()
		}
		return err
	}
	return c.empty()
}

func (a *API) handleGetItemContent(c *Ctx) error {
	item, err := a.S.LoadItemByName(a.S.DB, c.owner.ID, pathToName(c.sub.ID))
	if err != nil {
		return err
	}
	if item == nil {
		return apperr.NotFound(fmt.Sprintf("Not found: %s", c.sub.ID))
	}
	full, err := a.S.LoadItemWithContentByID(a.S.DB, item.ID)
	if err != nil {
		return err
	}
	if full == nil {
		return apperr.NotFound(fmt.Sprintf("Not found: %s", c.sub.ID))
	}
	content, err := full.SerializedContent()
	if err != nil {
		return err
	}
	return c.respondItemContent(full, content)
}

func (a *API) handlePutItemContent(c *Ctx) error {
	if err := c.parseBody(); err != nil {
		return err
	}
	var items []model.SaveFromRawItem
	if c.hasFile {
		body := c.fileContent
		if body == nil {
			body = []byte{}
		}
		items = []model.SaveFromRawItem{{Name: pathToName(c.sub.ID), Body: body}}
	} else {
		items = []model.SaveFromRawItem{{Name: pathToName(c.sub.ID), Body: []byte{}}}
	}
	shareID := c.r.URL.Query().Get("share_id")

	var result map[string]*model.SaveResult
	err := a.S.WithTx(func(tx *sql.Tx) error {
		var err error
		result, err = a.S.SaveFromRawContent(tx, c.owner, items, shareID)
		return err
	})
	if err != nil {
		return err
	}
	name := items[0].Name
	res := result[name]
	if res == nil {
		return nil
	}
	if res.Err != nil {
		return res.Err
	}
	return c.json(itemApiOutput(res.Item))
}

func (a *API) handleItemDelta(c *Ctx) error {
	q := c.r.URL.Query()
	limit := 200
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			return apperr.BadRequest("Limit must be an integer from 1 to 1000")
		}
		limit = n
	}
	cursor := q.Get("cursor")
	out, err := a.S.DeltaChanges(a.S.DB, c.owner.ID, cursor, limit)
	if err != nil {
		return err
	}
	return c.json(out)
}

func (a *API) handleItemChildren(c *Ctx) error {
	limit, page, orderBy, orderDir, err := parsePaginationFromQuery(c)
	if err != nil {
		return err
	}
	parentName := pathToName(c.sub.ID)
	out, err := a.S.Children(a.S.DB, c.owner.ID, parentName, limit, page, orderBy, orderDir)
	if err != nil {
		return err
	}
	return c.json(out)
}

func (a *API) handleBatchItemsPut(c *Ctx) error {
	if c.owner.CanUpload == 0 {
		return apperr.Forbidden("Uploading content is disabled")
	}
	if err := c.parseBody(); err != nil {
		return err
	}
	rawItemsField, ok := c.fields["items"]
	if !ok {
		return apperr.BadRequest(`"items" must be an array`)
	}
	arr, ok := rawItemsField.([]any)
	if !ok {
		return apperr.BadRequest(`"items" must be an array`)
	}

	var items []model.SaveFromRawItem
	var totalSize int
	for _, entry := range arr {
		m, ok := entry.(map[string]any)
		if !ok {
			return apperr.BadRequest(`Each item must have a "name" string`)
		}
		nameVal, ok := m["name"].(string)
		if !ok {
			return apperr.BadRequest(`Each item must have a "name" string`)
		}
		var bodyStr string
		hasBody := false
		if bv, exists := m["body"]; exists && bv != nil {
			sVal, ok := bv.(string)
			if !ok {
				return apperr.BadRequest(`An item "body" must be a string`)
			}
			bodyStr = sVal
			hasBody = true
		}
		totalSize += utf8.RuneCountInString(nameVal)
		if hasBody {
			totalSize += utf8.RuneCountInString(bodyStr)
		}
		if totalSize > 1024*1024 {
			return apperr.PayloadTooLarge("Size of items is over the limit (1.0 MB)")
		}
		items = append(items, model.SaveFromRawItem{Name: nameVal, Body: []byte(bodyStr)})
	}

	var result map[string]*model.SaveResult
	err := a.S.WithTx(func(tx *sql.Tx) error {
		var err error
		result, err = a.S.SaveFromRawContent(tx, c.owner, items, "")
		return err
	})
	if err != nil {
		return err
	}

	output := map[string]any{}
	for _, raw := range items {
		res := result[raw.Name]
		entry := map[string]any{"item": nil, "error": nil}
		if res != nil {
			if res.Err != nil {
				entry["error"] = apperr.ToAPIOutput(res.Err)
			} else if res.Item != nil {
				entry["item"] = itemApiOutput(res.Item)
			}
		}
		output[raw.Name] = entry
	}
	return c.json(map[string]any{"items": output, "has_more": false})
}

func (a *API) handleBatchItemsDelete(c *Ctx) error {
	if err := c.parseBody(); err != nil {
		return err
	}
	rawItemsField, ok := c.fields["items"]
	if !ok {
		return apperr.BadRequest("body.items must be an array")
	}
	arr, ok := rawItemsField.([]any)
	if !ok {
		return apperr.BadRequest("body.items must be an array")
	}
	if len(arr) > 100 {
		return apperr.PayloadTooLarge("Unable to delete more than 100 items at a time")
	}
	names := make([]string, 0, len(arr))
	for _, v := range arr {
		sVal, ok := v.(string)
		if !ok {
			return apperr.BadRequest("array entry is not a string (in body.items)")
		}
		names = append(names, sVal)
	}

	batchResponse := map[string]any{}
	err := a.S.WithTx(func(tx *sql.Tx) error {
		loaded, err := a.S.LoadItemsByNames(tx, []string{c.owner.ID}, names, false)
		if err != nil {
			return err
		}
		var rootFolders, otherItems []*model.Item
		for _, it := range loaded {
			if it.IsRootSharedFolder() {
				rootFolders = append(rootFolders, it)
			} else {
				otherItems = append(otherItems, it)
			}
		}
		checkAndDelete := func(items []*model.Item) ([]*model.Item, error) {
			var allowed []*model.Item
			for _, it := range items {
				if err := a.S.CheckItemAllowed(tx, c.owner, "delete", it); err != nil {
					batchResponse[it.Name] = map[string]any{"error": apperr.ToAPIOutput(err)}
					continue
				}
				allowed = append(allowed, it)
				batchResponse[it.Name] = map[string]any{}
			}
			return allowed, nil
		}
		if len(rootFolders) > 0 {
			allowed, err := checkAndDelete(rootFolders)
			if err != nil {
				return err
			}
			if err := a.S.DeleteForUser(tx, c.owner.ID, allowed, true); err != nil {
				return err
			}
			otherNames := make([]string, 0, len(otherItems))
			for _, it := range otherItems {
				otherNames = append(otherNames, it.Name)
			}
			otherItems, err = a.S.LoadItemsByNames(tx, []string{c.owner.ID}, otherNames, false)
			if err != nil {
				return err
			}
		}
		allowed, err := checkAndDelete(otherItems)
		if err != nil {
			return err
		}
		if err := a.S.DeleteForUser(tx, c.owner.ID, allowed, true); err != nil {
			return err
		}
		for _, name := range names {
			if _, ok := batchResponse[name]; !ok {
				batchResponse[name] = map[string]any{"error": apperr.ToAPIOutput(apperr.NotFound(fmt.Sprintf("Not found: %s", name)))}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return c.json(map[string]any{"items": batchResponse, "has_more": false})
}

func (a *API) handleBatch(c *Ctx) error {
	return apperr.New(500, "Not enabled")
}

func (a *API) handleGetLocks(c *Ctx) error {
	locks, err := a.S.AllLocks(c.owner.ID)
	if err != nil {
		return err
	}
	return c.json(map[string]any{"items": locks, "has_more": false})
}

func (a *API) handleAcquireLock(c *Ctx) error {
	if err := c.parseBody(); err != nil {
		return err
	}
	lockType, _ := c.fieldInt("type")
	clientType, _ := c.fieldInt("clientType")
	clientID := c.fieldStr("clientId")
	lock, err := a.S.AcquireLock(c.owner.ID, lockType, clientType, clientID)
	if err != nil {
		return err
	}
	return c.json(lock)
}

func (a *API) handleReleaseLock(c *Ctx) error {
	lockType, clientType, clientID, err := model.LockNameToObject(c.sub.ID)
	if err != nil {
		return err
	}
	if err := a.S.ReleaseLock(c.owner.ID, lockType, clientType, clientID); err != nil {
		return err
	}
	return c.empty()
}

func (a *API) handleEvents(c *Ctx) error {
	if err := c.parseBody(); err != nil {
		return err
	}
	name := c.fieldStr("name")
	if name != "syncStart" {
		return apperr.NotFound("Unknown event name")
	}
	return c.empty()
}

func (a *API) handleCreateShare(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	if err := c.parseBody(); err != nil {
		return err
	}
	folderID := c.fieldStr("folder_id")
	noteID := c.fieldStr("note_id")
	masterKeyID := c.fieldStr("master_key_id")
	shareType, hasType := c.fieldInt("type")
	recursive, _ := c.fieldInt("recursive")

	var share *model.Share
	err := a.S.WithTx(func(tx *sql.Tx) error {
		var err error
		if folderID != "" {
			if hasType && shareType == model.ShareTypePublishedFolder {
				share, err = a.S.SharePublishedFolder(tx, c.owner, folderID)
			} else {
				share, err = a.S.ShareFolder(tx, c.owner, folderID, masterKeyID)
			}
		} else if noteID != "" {
			share, err = a.S.ShareNote(tx, c.owner, noteID, masterKeyID, recursive == 1)
		} else {
			err = apperr.BadRequest("Either folder_id or note_id must be provided")
		}
		return err
	})
	if err != nil {
		return err
	}
	return c.json(share.ToRawMap())
}

func (a *API) handleListShares(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	owned, err := model.SharesByUser(a.S.DB, c.owner.ID, nil)
	if err != nil {
		return err
	}
	participated, err := model.ParticipatedSharesByUser(a.S.DB, c.owner.ID, nil)
	if err != nil {
		return err
	}
	items := []map[string]any{}
	for _, sh := range append(owned, participated...) {
		out := sh.ToApiOutput("")
		out["user"] = map[string]any{"id": sh.OwnerID}
		items = append(items, out)
	}
	return c.json(map[string]any{"items": items, "has_more": false})
}

func (a *API) handleGetShare(c *Ctx) error {
	share, err := model.LoadShare(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if share != nil && (share.Type == model.ShareTypeNote || share.Type == model.ShareTypePublishedFolder) {
		requesterID := ""
		if c.owner != nil {
			requesterID = c.owner.ID
		}
		out := share.ToApiOutput(requesterID)
		if requesterID != share.OwnerID {
			delete(out, "owner_id")
		}
		return c.json(out)
	}
	return apperr.NotFound("Not Found")
}

func (a *API) handleDeleteShare(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	share, err := model.LoadShare(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if share == nil || share.OwnerID != c.owner.ID {
		return apperr.Forbidden("no access to this share")
	}
	err = a.S.WithTx(func(tx *sql.Tx) error {
		return model.DeleteShare(tx, share)
	})
	if err != nil {
		return err
	}
	return c.empty()
}

func (a *API) handleListShareUsers(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	share, err := model.LoadShare(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if share == nil || share.OwnerID != c.owner.ID {
		return apperr.Forbidden("no access to this share")
	}
	sus, err := model.ShareUsersByShareID(a.S.DB, share.ID, nil)
	if err != nil {
		return err
	}
	userIDs := make([]string, 0, len(sus))
	for _, su := range sus {
		userIDs = append(userIDs, su.UserID)
	}
	users, err := a.S.LoadUsersByIDs(a.S.DB, userIDs)
	if err != nil {
		return err
	}
	userByID := map[string]*model.User{}
	for _, u := range users {
		userByID[u.ID] = u
	}
	items := []map[string]any{}
	for _, su := range sus {
		u := userByID[su.UserID]
		email := ""
		if u != nil {
			email = u.Email
		}
		items = append(items, map[string]any{
			"id":     su.ID,
			"status": su.Status,
			"user":   map[string]any{"id": su.UserID, "email": email},
		})
	}
	return c.json(map[string]any{"items": items, "has_more": false})
}

func (a *API) handleAddShareUser(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	if err := c.parseBody(); err != nil {
		return err
	}
	email := c.fieldStr("email")
	masterKey := c.fieldStr("master_key")
	shareID := c.sub.ID

	share, err := model.LoadShare(a.S.DB, shareID)
	if err != nil {
		return err
	}
	if share == nil {
		return apperr.NotFound(fmt.Sprintf("No such share: %s", shareID))
	}
	if share.OwnerID != c.owner.ID {
		return apperr.Forbidden("no access to this share")
	}
	if share.Type != model.ShareTypeFolder {
		return apperr.BadRequest("Only a shared notebook can have recipients")
	}
	if err := a.limiters.shareInvites.consume(c.owner.ID, "Too many invitations", limitUnitMinutes); err != nil {
		return err
	}

	user, err := a.S.LoadUserByEmail(a.S.DB, email)
	if err != nil {
		return err
	}
	if user == nil {
		return apperr.NotFound("User not found")
	}
	checkResource := &model.ShareUser{ShareID: shareID, UserID: user.ID, MasterKey: masterKey}
	if err := a.S.ShareUsersCheckAllowed(a.S.DB, c.owner, "create", checkResource); err != nil {
		return err
	}
	var out *model.ShareUser
	err = a.S.WithTx(func(tx *sql.Tx) error {
		var err error
		out, err = a.S.AddShareUserByEmail(tx, shareID, user.Email, masterKey)
		return err
	})
	if err != nil {
		return err
	}
	return c.json(out.ToRawMap())
}

func (a *API) handleListMyShareUsers(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	sus, err := model.ShareUsersByUserID(a.S.DB, c.owner.ID)
	if err != nil {
		return err
	}
	items := []map[string]any{}
	for _, su := range sus {
		share, err := model.LoadShare(a.S.DB, su.ShareID)
		if err != nil || share == nil {
			if err != nil {
				return err
			}
			continue
		}
		sharer, err := a.S.LoadUserByID(a.S.DB, share.OwnerID)
		if err != nil {
			return err
		}
		if su.Status == model.ShareUserStatusWaiting && (sharer == nil || !sharer.IsEnabled()) {
			continue
		}
		fullName, email := "", ""
		if sharer != nil {
			fullName = sharer.FullName
			email = sharer.Email
		}
		items = append(items, map[string]any{
			"id":         su.ID,
			"status":     su.Status,
			"master_key": su.MasterKey,
			"can_read":   1,
			"can_write":  1,
			"share": map[string]any{
				"id":        share.ID,
				"folder_id": share.FolderID,
				"user":      map[string]any{"full_name": fullName, "email": email},
			},
		})
	}
	return c.json(map[string]any{"items": items, "has_more": false})
}

func (a *API) handlePatchShareUser(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	su, err := model.LoadShareUser(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if su == nil {
		return apperr.NotFound("Not Found")
	}
	if err := a.S.ShareUsersCheckAllowed(a.S.DB, c.owner, "update", su); err != nil {
		return err
	}
	if c.owner.ID != su.UserID {
		return apperr.Forbidden("only the recipient can accept or reject a share")
	}
	if err := c.parseBody(); err != nil {
		return err
	}
	statusVal, hasStatus := c.fieldInt("status")
	if !hasStatus && c.fields["status"] == nil {
		return apperr.BadRequest("Only setting status is supported")
	}
	if !hasStatus {
		return apperr.BadRequest("Invalid status")
	}
	if statusVal != model.ShareUserStatusAccepted && statusVal != model.ShareUserStatusRejected {
		return apperr.BadRequest(fmt.Sprintf("Invalid status: %s", c.fieldStr("status")))
	}
	var out *model.ShareUser
	err = a.S.WithTx(func(tx *sql.Tx) error {
		var err error
		out, err = a.S.SetShareUserStatus(tx, su.ShareID, su.UserID, statusVal)
		return err
	})
	if err != nil {
		return err
	}
	return c.json(out.ToRawMap())
}

func (a *API) handleDeleteShareUser(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	su, err := model.LoadShareUser(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if su == nil {
		return apperr.NotFound("Not Found")
	}
	if err := a.S.ShareUsersCheckAllowed(a.S.DB, c.owner, "delete", su); err != nil {
		return err
	}
	err = a.S.WithTx(func(tx *sql.Tx) error {
		return model.DeleteShareUser(tx, su)
	})
	if err != nil {
		return err
	}
	return c.empty()
}

func (a *API) handleListUsers(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	if c.owner.IsAdmin == 0 {
		return apperr.Forbidden("non-admin cannot list users")
	}
	items, err := a.S.ListUsers(a.S.DB)
	if err != nil {
		return err
	}
	return c.json(map[string]any{"items": items, "has_more": false})
}

func (a *API) handleGetUser(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	user, err := a.S.LoadUserByID(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if user == nil {
		return apperr.NotFound(fmt.Sprintf("No user with ID %s", c.sub.ID))
	}
	if c.owner.IsAdmin == 0 && c.owner.ID != user.ID {
		return apperr.Forbidden("cannot view other users")
	}
	return c.json(userApiOutput(user))
}

func (a *API) handleCreateUser(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	if c.owner.IsAdmin == 0 {
		return apperr.Forbidden("non-admin user cannot create a new user")
	}
	if err := c.parseBody(); err != nil {
		return err
	}
	input := map[string]any{}
	for _, k := range userApiInputFields {
		if v, ok := c.fields[k]; ok {
			input[k] = v
		}
	}
	input["password"] = uuidgen()
	input["must_set_password"] = 1
	input["email_confirmed"] = 0

	var user *model.User
	err := a.S.WithTx(func(tx *sql.Tx) error {
		var err error
		user, err = a.S.CreateUser(tx, input)
		return err
	})
	if err != nil {
		return err
	}
	return c.json(userApiOutput(user))
}

func (a *API) handleGetUserPublicKey(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	if err := a.limiters.shareInvites.consume(c.owner.ID, "Too many invitations", limitUnitMinutes); err != nil {
		return err
	}
	user, err := a.S.LoadUserByEmail(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if user == nil {
		return c.empty()
	}
	ppk, err := a.S.PublicPrivateKey(a.S.DB, user.ID)
	if err != nil {
		return err
	}
	if ppk == nil {
		return c.empty()
	}
	return c.json(map[string]any{"id": valueToString(ppk["id"]), "publicKey": valueToString(ppk["publicKey"])})
}

func (a *API) handleDeleteUser(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	user, err := a.S.LoadUserByID(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if user == nil {
		return apperr.NotFound(fmt.Sprintf("No user with ID %s", c.sub.ID))
	}
	if c.owner.IsAdmin == 0 {
		return apperr.Forbidden("only admins can delete users")
	}
	if c.owner.ID == user.ID {
		return apperr.Forbidden("cannot delete own user")
	}
	err = a.S.WithTx(func(tx *sql.Tx) error {
		return a.S.DeleteUser(tx, user.ID)
	})
	if err != nil {
		return err
	}
	return c.empty()
}

func (a *API) handlePatchUser(c *Ctx) error {
	if err := c.requireOwner(); err != nil {
		return err
	}
	user, err := a.S.LoadUserByID(a.S.DB, c.sub.ID)
	if err != nil {
		return err
	}
	if user == nil {
		return apperr.NotFound(fmt.Sprintf("No user with ID %s", c.sub.ID))
	}
	if err := c.parseBody(); err != nil {
		return err
	}

	posted := map[string]any{}
	for _, k := range userApiInputFields {
		if v, ok := c.fields[k]; ok {
			posted[k] = v
		}
	}

	if c.owner.IsAdmin == 0 && c.owner.ID != user.ID {
		return apperr.Forbidden("non-admin user cannot modify another user")
	}
	if c.owner.IsAdmin == 1 && c.owner.ID == user.ID {
		if v, ok := posted["is_admin"]; ok && apiToInt(v) == 0 {
			return apperr.Forbidden("admin user cannot make themselves a non-admin")
		}
	}
	if c.owner.IsAdmin == 0 {
		allowed := map[string]bool{"full_name": true, "email": true, "password": true}
		for k := range posted {
			if allowed[k] {
				continue
			}
			prev := ""
			switch k {
			case "is_admin":
				prev = strconv.Itoa(user.IsAdmin)
			}
			if valueToString(posted[k]) != prev {
				return apperr.Forbidden(fmt.Sprintf("non-admin user cannot change %q", k))
			}
		}
	}

	newEmail := ""
	pendingEmail := ""
	if v, ok := posted["email"]; ok {
		candidate := model.FormatUserEmail(valueToString(v))
		if candidate == "" {
			return apperr.Unprocessable("email must be set")
		}
		if candidate != user.Email {
			if err := model.ValidateEmailAddress(candidate); err != nil {
				return err
			}
			if c.owner.IsAdmin == 1 {
				newEmail = candidate
			} else {
				if !model.IsValidEmailRecipient(candidate) {
					return apperr.Unprocessable("Invalid email address")
				}
				pendingEmail = candidate
			}
		}
	}
	passwordStr := ""
	if v, ok := posted["password"]; ok {
		passwordStr = valueToString(v)
		if passwordStr == "" {
			return apperr.Unprocessable("password must be set")
		}
	}

	if pendingEmail != "" {
		if err := a.limiters.emailChanges.check(user.ID, "Too many email changes", limitUnitMinutes); err != nil {
			return err
		}
	}
	if c.owner.IsAdmin == 0 && (passwordStr != "" || pendingEmail != "") {
		currentPassword := c.fieldStr("current_password")
		if currentPassword == "" || !model.CheckPassword(currentPassword, user.Password) {
			return apperr.Unprocessable("The current password is incorrect")
		}
	}
	if pendingEmail != "" {
		if err := a.limiters.emailChanges.consume(user.ID, "Too many email changes", limitUnitMinutes); err != nil {
			return err
		}
	}

	sets := map[string]any{}
	if v, ok := posted["full_name"]; ok {
		fullName := valueToString(v)
		if len(fullName) > 256 {
			return apperr.Unprocessable("Full name must be at most 256 characters")
		}
		sets["full_name"] = fullName
	}
	if newEmail != "" {
		existing, err := a.S.LoadUserByEmail(a.S.DB, newEmail)
		if err != nil {
			return err
		}
		if existing != nil && existing.ID != user.ID {
			return apperr.Unprocessable(fmt.Sprintf("there is already a user with this email: %s", newEmail))
		}
		sets["email"] = newEmail
	}
	if passwordStr != "" {
		if model.IsHashedPassword(passwordStr) {
			return apperr.BadRequest(fmt.Sprintf("Unable to save user because password already seems to be hashed. User id: %s", user.ID))
		}
		if len(passwordStr) > 256 {
			return apperr.Unprocessable("The password cannot be longer than 256 characters")
		}
		hashed, err := model.HashPassword(passwordStr)
		if err != nil {
			return err
		}
		sets["password"] = hashed
		if _, ok := posted["must_set_password"]; !ok {
			sets["must_set_password"] = 0
		}
	}
	if v, ok := posted["is_admin"]; ok {
		sets["is_admin"] = apiToInt(v)
	}
	if v, ok := posted["account_type"]; ok {
		sets["account_type"] = apiToInt(v)
	}
	if v, ok := posted["can_upload"]; ok {
		sets["can_upload"] = apiToInt(v)
	}
	if v, ok := posted["must_set_password"]; ok {
		sets["must_set_password"] = apiToInt(v)
	}
	if v, ok := posted["is_external"]; ok {
		sets["is_external"] = apiToInt(v)
	}
	if v, ok := posted["sso_auth_code"]; ok {
		sets["sso_auth_code"] = valueToString(v)
	}
	if v, ok := posted["sso_auth_code_expire_at"]; ok {
		sets["sso_auth_code_expire_at"] = apiToInt64(v)
	}
	if v, ok := posted["max_item_size"]; ok {
		if v == nil {
			sets["max_item_size"] = nil
		} else {
			sets["max_item_size"] = apiToInt64(v)
		}
	}
	if v, ok := posted["max_total_item_size"]; ok {
		if v == nil {
			sets["max_total_item_size"] = nil
		} else {
			sets["max_total_item_size"] = apiToInt64(v)
		}
	}
	if v, ok := posted["can_share_folder"]; ok {
		if v == nil {
			sets["can_share_folder"] = nil
		} else {
			sets["can_share_folder"] = apiToInt(v)
		}
	}
	if v, ok := posted["can_receive_folder"]; ok {
		if v == nil {
			sets["can_receive_folder"] = nil
		} else {
			sets["can_receive_folder"] = apiToInt(v)
		}
	}
	sets["updated_time"] = apiNowMs()

	err = a.S.WithTx(func(tx *sql.Tx) error {
		if err := a.S.UpdateUserFields(tx, user.ID, sets); err != nil {
			return err
		}
		if pendingEmail != "" {
			if err := model.KVSet(tx, "newEmail::"+user.ID, pendingEmail); err != nil {
				return err
			}
		}
		if passwordStr != "" {
			if pendingEmail == "" {
				if err := model.KVDelete(tx, "newEmail::"+user.ID); err != nil {
					return err
				}
			}
			exceptSession := ""
			if c.owner.ID == user.ID {
				exceptSession = c.r.Header.Get("X-API-AUTH")
			}
			if exceptSession != "" {
				if _, err := tx.Exec("DELETE FROM sessions WHERE user_id = ? AND id != ?", user.ID, exceptSession); err != nil {
					return err
				}
			} else {
				if _, err := tx.Exec("DELETE FROM sessions WHERE user_id = ?", user.ID); err != nil {
					return err
				}
			}
			if _, err := tx.Exec("DELETE FROM applications WHERE user_id = ?", user.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return c.empty()
}

func (a *API) handleDebug(c *Ctx) error {
	if a.S.Cfg.Env != "dev" {
		return apperr.Forbidden("Forbidden")
	}
	if err := c.parseBody(); err != nil {
		return err
	}
	action := c.fieldStr("action")
	switch action {
	case "clearKeyValues":
		return model.KVDeleteAll(a.S.DB)
	case "clearDatabase":
		for _, table := range []string{"users", "sessions", "applications", "items", "user_items", "item_resources", "shares", "share_users", "changes_2", "key_values"} {
			if _, err := a.S.DB.Exec("DELETE FROM " + table); err != nil {
				return err
			}
		}
	}
	return c.empty()
}

func (a *API) setupRoutes() *Router {
	rt := &Router{routes: map[string]map[string]routeEntry{}, a: a}
	if u, err := url.Parse(a.S.Cfg.BaseURL); err == nil {
		rt.basePath = strings.TrimRight(u.Path, "/")
	}
	rm := map[string]func(c *Ctx) error{
		"ping":             a.handlePing,
		"sessions":         a.handleCreateSession,
		"login_with_code":  a.handleLoginWithCode,
		"application_auth": a.handleApplicationAuth,
		"getItem":          a.handleGetItem,
		"deleteItem":       a.handleDeleteItem,
		"getItemContent":   a.handleGetItemContent,
		"putItemContent":   a.handlePutItemContent,
		"itemDelta":        a.handleItemDelta,
		"itemChildren":     a.handleItemChildren,
		"batchItemsPut":    a.handleBatchItemsPut,
		"batchItemsDelete": a.handleBatchItemsDelete,
		"batch":            a.handleBatch,
		"getLocks":         a.handleGetLocks,
		"acquireLock":      a.handleAcquireLock,
		"releaseLock":      a.handleReleaseLock,
		"events":           a.handleEvents,
		"createShare":      a.handleCreateShare,
		"listShares":       a.handleListShares,
		"getShare":         a.handleGetShare,
		"deleteShare":      a.handleDeleteShare,
		"listShareUsers":   a.handleListShareUsers,
		"addShareUser":     a.handleAddShareUser,
		"listMyShareUsers": a.handleListMyShareUsers,
		"patchShareUser":   a.handlePatchShareUser,
		"deleteShareUser":  a.handleDeleteShareUser,
		"listUsers":        a.handleListUsers,
		"getUser":          a.handleGetUser,
		"createUser":       a.handleCreateUser,
		"getUserPublicKey": a.handleGetUserPublicKey,
		"deleteUser":       a.handleDeleteUser,
		"patchUser":        a.handlePatchUser,
		"debug":            a.handleDebug,
	}

	rt.add("GET", "api/ping", true, rm["ping"])
	rt.add("POST", "api/sessions", true, rm["sessions"])
	rt.add("GET", "api/login_with_code/:id", true, rm["login_with_code"])
	rt.add("GET", "api/application_auth/:id", true, rm["application_auth"])

	rt.add("GET", "api/items/:id", false, rm["getItem"])
	rt.add("DELETE", "api/items/:id", false, rm["deleteItem"])
	rt.add("GET", "api/items/:id/content", false, rm["getItemContent"])
	rt.add("PUT", "api/items/:id/content", false, rm["putItemContent"])
	rt.add("GET", "api/items/:id/delta", false, rm["itemDelta"])
	rt.add("GET", "api/items/:id/children", false, rm["itemChildren"])

	rt.add("PUT", "api/batch_items", false, rm["batchItemsPut"])
	rt.add("DELETE", "api/batch_items", false, rm["batchItemsDelete"])
	rt.add("POST", "api/batch", false, rm["batch"])

	rt.add("GET", "api/locks", false, rm["getLocks"])
	rt.add("POST", "api/locks", false, rm["acquireLock"])
	rt.add("DELETE", "api/locks/:id", false, rm["releaseLock"])

	rt.add("POST", "api/events", false, rm["events"])

	rt.add("GET", "api/shares", false, rm["listShares"])
	rt.add("POST", "api/shares", false, rm["createShare"])
	rt.add("GET", "api/shares/:id", true, rm["getShare"])
	rt.add("DELETE", "api/shares/:id", false, rm["deleteShare"])
	rt.add("GET", "api/shares/:id/users", false, rm["listShareUsers"])
	rt.add("POST", "api/shares/:id/users", false, rm["addShareUser"])

	rt.add("GET", "api/share_users", false, rm["listMyShareUsers"])
	rt.add("PATCH", "api/share_users/:id", false, rm["patchShareUser"])
	rt.add("DELETE", "api/share_users/:id", false, rm["deleteShareUser"])

	rt.add("GET", "api/users", false, rm["listUsers"])
	rt.add("POST", "api/users", false, rm["createUser"])
	rt.add("GET", "api/users/:id", false, rm["getUser"])
	rt.add("PATCH", "api/users/:id", false, rm["patchUser"])
	rt.add("DELETE", "api/users/:id", false, rm["deleteUser"])
	rt.add("GET", "api/users/:id/public_key", false, rm["getUserPublicKey"])

	rt.add("POST", "api/debug", true, rm["debug"])

	return rt
}
