CREATE TABLE IF NOT EXISTS users (
  id varchar(32) NOT NULL,
  email varchar(255) NOT NULL,
  password varchar(255) NOT NULL,
  full_name varchar(255) NOT NULL DEFAULT '',
  is_admin tinyint NOT NULL DEFAULT 0,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  email_confirmed tinyint NOT NULL DEFAULT 0,
  must_set_password tinyint NOT NULL DEFAULT 0,
  account_type int NOT NULL DEFAULT 0,
  can_upload tinyint NOT NULL DEFAULT 1,
  max_item_size bigint NULL DEFAULT NULL,
  can_share_folder tinyint NULL DEFAULT NULL,
  can_share_note tinyint NULL DEFAULT NULL,
  max_total_item_size bigint NULL DEFAULT NULL,
  total_item_size bigint NOT NULL DEFAULT 0,
  enabled tinyint NULL DEFAULT 1,
  disabled_time bigint NOT NULL DEFAULT 0,
  can_receive_folder tinyint NULL DEFAULT NULL,
  totp_secret varchar(255) NOT NULL DEFAULT '',
  is_external tinyint NOT NULL DEFAULT 0,
  sso_auth_code varchar(255) NOT NULL DEFAULT '',
  sso_auth_code_expire_at bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE KEY users_email_unique (email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS sessions (
  id varchar(32) NOT NULL,
  user_id varchar(32) NOT NULL,
  auth_code varchar(32) NOT NULL DEFAULT '',
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  application_id char(36) NULL DEFAULT NULL,
  PRIMARY KEY (id),
  KEY sessions_application_id_index (application_id),
  KEY sessions_user_id_index (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS applications (
  id char(36) NOT NULL,
  user_id varchar(32) NOT NULL DEFAULT '',
  password text NULL,
  version varchar(16) NOT NULL DEFAULT '',
  platform int NOT NULL DEFAULT 0,
  ip varchar(64) NOT NULL DEFAULT '',
  type int NOT NULL DEFAULT 0,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  last_access_time bigint NULL DEFAULT 0,
  PRIMARY KEY (id),
  KEY applications_user_id_index (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS items (
  id varchar(32) NOT NULL,
  name varchar(255) NOT NULL,
  mime_type varchar(128) NOT NULL DEFAULT 'application/octet-stream',
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  content longblob NOT NULL,
  content_size bigint NOT NULL DEFAULT 0,
  jop_id varchar(32) NOT NULL DEFAULT '',
  jop_parent_id varchar(32) NOT NULL DEFAULT '',
  jop_share_id varchar(32) NOT NULL DEFAULT '',
  jop_type int NOT NULL DEFAULT 0,
  jop_encryption_applied tinyint NOT NULL DEFAULT 0,
  jop_updated_time bigint NOT NULL DEFAULT 0,
  owner_id varchar(32) NOT NULL,
  content_storage_id int NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  UNIQUE KEY items_name_owner_id_unique (name, owner_id),
  KEY items_name_index (name),
  KEY items_content_storage_id_index (content_storage_id),
  KEY items_jop_id_index (jop_id),
  KEY items_jop_parent_id_index (jop_parent_id),
  KEY items_jop_share_id_index (jop_share_id),
  KEY items_jop_type_index (jop_type),
  KEY items_owner_id_index (owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS user_items (
  id bigint NOT NULL AUTO_INCREMENT,
  user_id varchar(32) NOT NULL,
  item_id varchar(32) NOT NULL,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY user_items_user_id_item_id_unique (user_id, item_id),
  KEY user_items_item_id_index (item_id),
  KEY user_items_user_id_index (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS item_resources (
  id bigint NOT NULL AUTO_INCREMENT,
  item_id varchar(32) NOT NULL,
  resource_id varchar(32) NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY item_resources_item_id_resource_id_unique (item_id, resource_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS shares (
  id varchar(32) NOT NULL,
  owner_id varchar(32) NOT NULL,
  item_id varchar(32) NOT NULL,
  type int NOT NULL,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  folder_id varchar(32) NOT NULL DEFAULT '',
  note_id varchar(32) NOT NULL DEFAULT '',
  master_key_id varchar(32) NOT NULL DEFAULT '',
  `recursive` tinyint NULL DEFAULT 0,
  PRIMARY KEY (id),
  KEY shares_folder_id_index (folder_id),
  KEY shares_item_id_index (item_id),
  KEY shares_note_id_index (note_id),
  KEY shares_owner_id_index (owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS share_users (
  id varchar(32) NOT NULL,
  share_id varchar(32) NOT NULL,
  user_id varchar(32) NOT NULL,
  status int NOT NULL DEFAULT 0,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  master_key text NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY share_users_share_id_user_id_unique (share_id, user_id),
  KEY share_users_user_id_index (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS changes_2 (
  counter bigint NOT NULL AUTO_INCREMENT,
  id varchar(32) NOT NULL,
  item_id varchar(32) NOT NULL,
  user_id varchar(32) NOT NULL DEFAULT '',
  item_name text NOT NULL,
  previous_share_id varchar(32) NOT NULL DEFAULT '',
  item_type int NOT NULL,
  type int NOT NULL,
  updated_time bigint NOT NULL,
  created_time bigint NOT NULL,
  PRIMARY KEY (counter),
  UNIQUE KEY changes_2_id_unique (id),
  UNIQUE KEY changes_2_user_id_counter_unique (user_id, counter),
  KEY changes_2_item_id_index (item_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS key_values (
  id bigint NOT NULL AUTO_INCREMENT,
  `key` varchar(255) NOT NULL,
  type int NOT NULL,
  value longtext NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY key_values_key_unique (`key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
