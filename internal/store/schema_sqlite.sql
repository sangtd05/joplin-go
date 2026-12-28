CREATE TABLE IF NOT EXISTS users (
  id varchar(32) NOT NULL,
  email varchar(255) NOT NULL,
  password varchar(255) NOT NULL,
  full_name varchar(255) NOT NULL DEFAULT '',
  is_admin integer NOT NULL DEFAULT 0,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  email_confirmed integer NOT NULL DEFAULT 0,
  must_set_password integer NOT NULL DEFAULT 0,
  account_type integer NOT NULL DEFAULT 0,
  can_upload integer NOT NULL DEFAULT 1,
  max_item_size bigint NULL DEFAULT NULL,
  can_share_folder integer NULL DEFAULT NULL,
  can_share_note integer NULL DEFAULT NULL,
  max_total_item_size bigint NULL DEFAULT NULL,
  total_item_size bigint NOT NULL DEFAULT 0,
  enabled integer NULL DEFAULT 1,
  disabled_time bigint NOT NULL DEFAULT 0,
  can_receive_folder integer NULL DEFAULT NULL,
  totp_secret varchar(255) NOT NULL DEFAULT '',
  is_external integer NOT NULL DEFAULT 0,
  sso_auth_code varchar(255) NOT NULL DEFAULT '',
  sso_auth_code_expire_at bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (id),
  CONSTRAINT users_email_unique UNIQUE (email)
);

CREATE TABLE IF NOT EXISTS sessions (
  id varchar(32) NOT NULL,
  user_id varchar(32) NOT NULL,
  auth_code varchar(32) NOT NULL DEFAULT '',
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  application_id char(36) NULL DEFAULT NULL,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS sessions_application_id_index ON sessions (application_id);

CREATE INDEX IF NOT EXISTS sessions_user_id_index ON sessions (user_id);

CREATE TABLE IF NOT EXISTS applications (
  id char(36) NOT NULL,
  user_id varchar(32) NOT NULL DEFAULT '',
  password text NULL,
  version varchar(16) NOT NULL DEFAULT '',
  platform integer NOT NULL DEFAULT 0,
  ip varchar(64) NOT NULL DEFAULT '',
  type integer NOT NULL DEFAULT 0,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  last_access_time bigint NULL DEFAULT 0,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS applications_user_id_index ON applications (user_id);

CREATE TABLE IF NOT EXISTS items (
  id varchar(32) NOT NULL,
  name varchar(255) NOT NULL,
  mime_type varchar(128) NOT NULL DEFAULT 'application/octet-stream',
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  content blob NOT NULL,
  content_size bigint NOT NULL DEFAULT 0,
  jop_id varchar(32) NOT NULL DEFAULT '',
  jop_parent_id varchar(32) NOT NULL DEFAULT '',
  jop_share_id varchar(32) NOT NULL DEFAULT '',
  jop_type integer NOT NULL DEFAULT 0,
  jop_encryption_applied integer NOT NULL DEFAULT 0,
  jop_updated_time bigint NOT NULL DEFAULT 0,
  owner_id varchar(32) NOT NULL,
  content_storage_id integer NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  CONSTRAINT items_name_owner_id_unique UNIQUE (name, owner_id)
);

CREATE INDEX IF NOT EXISTS items_name_index ON items (name);

CREATE INDEX IF NOT EXISTS items_content_storage_id_index ON items (content_storage_id);

CREATE INDEX IF NOT EXISTS items_jop_id_index ON items (jop_id);

CREATE INDEX IF NOT EXISTS items_jop_parent_id_index ON items (jop_parent_id);

CREATE INDEX IF NOT EXISTS items_jop_share_id_index ON items (jop_share_id);

CREATE INDEX IF NOT EXISTS items_jop_type_index ON items (jop_type);

CREATE INDEX IF NOT EXISTS items_owner_id_index ON items (owner_id);

CREATE TABLE IF NOT EXISTS user_items (
  id integer PRIMARY KEY AUTOINCREMENT,
  user_id varchar(32) NOT NULL,
  item_id varchar(32) NOT NULL,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  CONSTRAINT user_items_user_id_item_id_unique UNIQUE (user_id, item_id)
);

CREATE INDEX IF NOT EXISTS user_items_item_id_index ON user_items (item_id);

CREATE INDEX IF NOT EXISTS user_items_user_id_index ON user_items (user_id);

CREATE TABLE IF NOT EXISTS item_resources (
  id integer PRIMARY KEY AUTOINCREMENT,
  item_id varchar(32) NOT NULL,
  resource_id varchar(32) NOT NULL,
  CONSTRAINT item_resources_item_id_resource_id_unique UNIQUE (item_id, resource_id)
);

CREATE TABLE IF NOT EXISTS shares (
  id varchar(32) NOT NULL,
  owner_id varchar(32) NOT NULL,
  item_id varchar(32) NOT NULL,
  type integer NOT NULL,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  folder_id varchar(32) NOT NULL DEFAULT '',
  note_id varchar(32) NOT NULL DEFAULT '',
  master_key_id varchar(32) NOT NULL DEFAULT '',
  "recursive" integer NULL DEFAULT 0,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS shares_folder_id_index ON shares (folder_id);

CREATE INDEX IF NOT EXISTS shares_item_id_index ON shares (item_id);

CREATE INDEX IF NOT EXISTS shares_note_id_index ON shares (note_id);

CREATE INDEX IF NOT EXISTS shares_owner_id_index ON shares (owner_id);

CREATE TABLE IF NOT EXISTS share_users (
  id varchar(32) NOT NULL,
  share_id varchar(32) NOT NULL,
  user_id varchar(32) NOT NULL,
  status integer NOT NULL DEFAULT 0,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  master_key text NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT share_users_share_id_user_id_unique UNIQUE (share_id, user_id)
);

CREATE INDEX IF NOT EXISTS share_users_user_id_index ON share_users (user_id);

CREATE TABLE IF NOT EXISTS changes_2 (
  counter integer PRIMARY KEY AUTOINCREMENT,
  id varchar(32) NOT NULL,
  item_id varchar(32) NOT NULL,
  user_id varchar(32) NOT NULL DEFAULT '',
  item_name text NOT NULL,
  previous_share_id varchar(32) NOT NULL DEFAULT '',
  item_type integer NOT NULL,
  type integer NOT NULL,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  CONSTRAINT changes_2_id_unique UNIQUE (id),
  CONSTRAINT changes_2_user_id_counter_unique UNIQUE (user_id, counter)
);

CREATE INDEX IF NOT EXISTS changes_2_item_id_index ON changes_2 (item_id);

CREATE TABLE IF NOT EXISTS key_values (
  id integer PRIMARY KEY AUTOINCREMENT,
  "key" varchar(255) NOT NULL,
  type integer NOT NULL,
  value text NOT NULL,
  CONSTRAINT key_values_key_unique UNIQUE ("key")
);
