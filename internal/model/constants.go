package model

const (
	ChangeTypeCreate = 1
	ChangeTypeUpdate = 2
	ChangeTypeDelete = 3

	ItemTypeItem     = 1
	ItemTypeUserItem = 2
	ItemTypeUser     = 3

	ModelTypeNote      = 1
	ModelTypeFolder    = 2
	ModelTypeResource  = 4
	ModelTypeTag       = 5
	ModelTypeNoteTag   = 6
	ModelTypeMasterKey = 9
	ModelTypeRevision  = 13

	ShareTypeNote            = 1
	ShareTypeFolder          = 3
	ShareTypePublishedFolder = 4

	ShareUserStatusWaiting  = 0
	ShareUserStatusAccepted = 1
	ShareUserStatusRejected = 2

	LockTypeSync      = 1
	LockTypeExclusive = 2

	LockClientTypeDesktop = 1
	LockClientTypeMobile  = 2
	LockClientTypeCli     = 3

	defaultLockTTL = 3 * 60 * 1000
)
